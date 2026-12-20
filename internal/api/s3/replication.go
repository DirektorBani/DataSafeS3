package s3

import (
	"io"
	"net/http"

	"github.com/DirektorBani/datasafe/internal/metadata"
)

func (h *Handler) getBucketReplication(w http.ResponseWriter, r *http.Request, bucket string) {
	creds, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !h.authorize(w, r, creds, bucket, "", "s3:GetReplicationConfiguration") {
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	cfg, err := h.Svc.GetBucketReplication(sk)
	if err != nil {
		if err == metadata.ErrNotFound {
			writeError(w, r, http.StatusNotFound, "ReplicationConfigurationNotFoundError", "The replication configuration was not found")
			return
		}
		mapErr(w, r, err)
		return
	}
	writeXML(w, http.StatusOK, replicationConfigToXML(cfg))
}

func (h *Handler) putBucketReplication(w http.ResponseWriter, r *http.Request, bucket string) {
	creds, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !h.authorize(w, r, creds, bucket, "", "s3:PutReplicationConfiguration") {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "MalformedXML", "invalid xml")
		return
	}
	cfg, err := parseReplicationXML(raw)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "InvalidArgument", err.Error())
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	if err := h.Svc.PutBucketReplication(sk, cfg); err != nil {
		if err == errReplicationVersioning {
			writeError(w, r, http.StatusBadRequest, "InvalidRequest", err.Error())
			return
		}
		if err == metadata.ErrInvalidArgument {
			writeError(w, r, http.StatusBadRequest, "InvalidArgument", err.Error())
			return
		}
		mapErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) deleteBucketReplication(w http.ResponseWriter, r *http.Request, bucket string) {
	creds, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !h.authorize(w, r, creds, bucket, "", "s3:DeleteReplicationConfiguration") {
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	if err := h.Svc.DeleteBucketReplication(sk); err != nil && err != metadata.ErrNotFound {
		mapErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeReplicationStatus(w http.ResponseWriter, rec metadata.ObjectRecord) {
	if rec.ReplicationStatus != "" {
		w.Header().Set("x-amz-replication-status", rec.ReplicationStatus)
	}
}
