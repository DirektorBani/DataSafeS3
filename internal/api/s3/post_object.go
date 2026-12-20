package s3

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/DirektorBani/datasafe/internal/auth"
	"github.com/DirektorBani/datasafe/internal/observability"
)

const postObjectMaxMemory = 32 << 20

type postObjectResult struct {
	XMLName  xml.Name `xml:"PostResponse"`
	Location string   `xml:"Location"`
	Bucket   string   `xml:"Bucket"`
	Key      string   `xml:"Key"`
	ETag     string   `xml:"ETag"`
}

func (h *Handler) postObject(w http.ResponseWriter, r *http.Request, bucket string) {
	if err := r.ParseMultipartForm(postObjectMaxMemory); err != nil {
		writeError(w, r, http.StatusBadRequest, "MalformedPOSTRequest", "invalid multipart form")
		return
	}
	fields := map[string]string{}
	for k, vals := range r.MultipartForm.Value {
		if len(vals) > 0 {
			fields[k] = vals[0]
		}
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "MalformedPOSTRequest", "file field is required")
		return
	}
	defer file.Close()

	creds, err := h.Svc.Signer.VerifyPOSTPolicy(fields, hdr.Size)
	if err != nil {
		switch err {
		case auth.ErrExpired:
			writeError(w, r, http.StatusForbidden, "AccessDenied", "Invalid according to Policy: Policy expired.")
		case auth.ErrSignatureMismatch, auth.ErrInvalidAuth, auth.ErrMissingAuth:
			writeError(w, r, http.StatusForbidden, "AccessDenied", "access denied")
		default:
			writeError(w, r, http.StatusForbidden, "AccessDenied", "Invalid according to Policy: "+err.Error())
		}
		return
	}
	formBucket := fieldCI(fields, "bucket")
	if formBucket != "" && formBucket != bucket {
		writeError(w, r, http.StatusForbidden, "AccessDenied", "bucket mismatch")
		return
	}
	key := fieldCI(fields, "key")
	if key == "" {
		writeError(w, r, http.StatusBadRequest, "InvalidArgument", "key is required")
		return
	}
	if strings.Contains(key, "${filename}") {
		key = strings.ReplaceAll(key, "${filename}", hdr.Filename)
	}
	if !h.validObjectKey(w, r, key) {
		return
	}
	if !h.authorize(w, r, creds, bucket, key, "s3:PutObject") {
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	contentType := fieldCI(fields, "Content-Type")
	if contentType == "" {
		contentType = hdr.Header.Get("Content-Type")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	meta := map[string]string{}
	for k, v := range fields {
		if strings.HasPrefix(strings.ToLower(k), "x-amz-meta-") {
			meta[k] = v
		}
	}
	ctx := WithObjectEvents(r.Context())
	rec, err := h.Svc.PutObject(ctx, sk, key, file, hdr.Size, contentType, meta)
	if err != nil {
		mapErr(w, r, err)
		return
	}
	observability.IncS3WriteOps(bucket)

	if redirect := firstNonEmpty(fieldCI(fields, "success_action_redirect"), fieldCI(fields, "redirect")); redirect != "" {
		u, err := url.Parse(redirect)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			writeError(w, r, http.StatusBadRequest, "InvalidArgument", "invalid redirect")
			return
		}
		q := u.Query()
		q.Set("bucket", bucket)
		q.Set("key", key)
		q.Set("etag", rec.ETag)
		u.RawQuery = q.Encode()
		http.Redirect(w, r, u.String(), http.StatusSeeOther)
		return
	}

	status := http.StatusNoContent
	switch fieldCI(fields, "success_action_status") {
	case "200":
		status = http.StatusOK
	case "201":
		status = http.StatusCreated
		loc := postLocation(r, h.domains(), bucket, key)
		w.Header().Set("ETag", rec.ETag)
		writeXML(w, status, postObjectResult{Location: loc, Bucket: bucket, Key: key, ETag: rec.ETag})
		return
	case "204", "":
		status = http.StatusNoContent
	}
	w.Header().Set("ETag", rec.ETag)
	if rec.VersionID != "" {
		w.Header().Set("x-amz-version-id", rec.VersionID)
	}
	w.Header().Set("Location", postLocation(r, h.domains(), bucket, key))
	w.WriteHeader(status)
}

func fieldCI(fields map[string]string, name string) string {
	if v, ok := fields[name]; ok {
		return v
	}
	for k, v := range fields {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func postLocation(r *http.Request, domains []string, bucket, key string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if _, _, virtual := ResolveRequest(r, domains); virtual {
		return fmt.Sprintf("%s://%s/%s", scheme, host, key)
	}
	return fmt.Sprintf("%s://%s/%s/%s", scheme, host, bucket, key)
}
