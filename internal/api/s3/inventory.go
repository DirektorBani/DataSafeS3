package s3

import (
	"encoding/xml"
	"io"
	"net/http"
	"strings"

	"github.com/DirektorBani/datasafe/internal/inventory"
	"github.com/DirektorBani/datasafe/internal/metadata"
)

type inventoryConfigurationXML struct {
	XMLName                xml.Name                    `xml:"InventoryConfiguration"`
	Xmlns                  string                      `xml:"xmlns,attr,omitempty"`
	ID                     string                      `xml:"Id"`
	IsEnabled              bool                        `xml:"IsEnabled"`
	Destination            inventoryDestinationXML     `xml:"Destination"`
	Schedule               inventoryScheduleXML        `xml:"Schedule"`
	Filter                 *inventoryFilterXML         `xml:"Filter,omitempty"`
	IncludedObjectVersions string                      `xml:"IncludedObjectVersions"`
	OptionalFields         *inventoryOptionalFieldsXML `xml:"OptionalFields,omitempty"`
}

type inventoryDestinationXML struct {
	S3BucketDestination inventoryS3DestXML `xml:"S3BucketDestination"`
}

type inventoryS3DestXML struct {
	AccountID string `xml:"AccountId,omitempty"`
	Bucket    string `xml:"Bucket"`
	Format    string `xml:"Format"`
	Prefix    string `xml:"Prefix,omitempty"`
}

type inventoryScheduleXML struct {
	Frequency string `xml:"Frequency"`
}

type inventoryFilterXML struct {
	Prefix string `xml:"Prefix"`
}

type inventoryOptionalFieldsXML struct {
	Field []string `xml:"Field"`
}

type listInventoryResultXML struct {
	XMLName                xml.Name                    `xml:"ListInventoryConfigurationsResult"`
	Xmlns                  string                      `xml:"xmlns,attr"`
	InventoryConfiguration []inventoryConfigurationXML `xml:"InventoryConfiguration"`
	IsTruncated            bool                        `xml:"IsTruncated"`
	ContinuationToken      string                      `xml:"ContinuationToken,omitempty"`
	NextContinuationToken  string                      `xml:"NextContinuationToken,omitempty"`
}

func destBucketName(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "arn:aws:s3:::")
	return raw
}

func inventoryFromXML(cfg inventoryConfigurationXML) metadata.InventoryConfig {
	out := metadata.InventoryConfig{
		ID:                     strings.TrimSpace(cfg.ID),
		Enabled:                cfg.IsEnabled,
		DestBucket:             destBucketName(cfg.Destination.S3BucketDestination.Bucket),
		DestPrefix:             cfg.Destination.S3BucketDestination.Prefix,
		DestFormat:             inventory.NormalizeFormat(cfg.Destination.S3BucketDestination.Format),
		DestAccount:            cfg.Destination.S3BucketDestination.AccountID,
		Schedule:               inventory.NormalizeSchedule(cfg.Schedule.Frequency),
		IncludedObjectVersions: cfg.IncludedObjectVersions,
	}
	if out.IncludedObjectVersions == "" {
		out.IncludedObjectVersions = "Current"
	}
	if cfg.Filter != nil {
		out.FilterPrefix = cfg.Filter.Prefix
	}
	if cfg.OptionalFields != nil {
		out.OptionalFields = cfg.OptionalFields.Field
	}
	return out
}

func inventoryToXML(cfg metadata.InventoryConfig) inventoryConfigurationXML {
	x := inventoryConfigurationXML{
		Xmlns:                  xmlNS,
		ID:                     cfg.ID,
		IsEnabled:              cfg.Enabled,
		IncludedObjectVersions: cfg.IncludedObjectVersions,
		Schedule:               inventoryScheduleXML{Frequency: cfg.Schedule},
		Destination: inventoryDestinationXML{S3BucketDestination: inventoryS3DestXML{
			AccountID: cfg.DestAccount,
			Bucket:    "arn:aws:s3:::" + cfg.DestBucket,
			Format:    cfg.DestFormat,
			Prefix:    cfg.DestPrefix,
		}},
	}
	if cfg.FilterPrefix != "" {
		x.Filter = &inventoryFilterXML{Prefix: cfg.FilterPrefix}
	}
	if len(cfg.OptionalFields) > 0 {
		x.OptionalFields = &inventoryOptionalFieldsXML{Field: cfg.OptionalFields}
	}
	return x
}

func (h *Handler) putBucketInventory(w http.ResponseWriter, r *http.Request, bucket string) {
	creds, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !h.authorize(w, r, creds, bucket, "", "s3:PutInventoryConfiguration") {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "InvalidArgument", "inventory id is required")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "MalformedXML", "invalid xml")
		return
	}
	var body inventoryConfigurationXML
	if err := xml.Unmarshal(raw, &body); err != nil {
		writeError(w, r, http.StatusBadRequest, "MalformedXML", "invalid xml")
		return
	}
	if body.ID == "" {
		body.ID = id
	}
	if body.ID != id {
		writeError(w, r, http.StatusBadRequest, "InvalidArgument", "inventory id mismatch")
		return
	}
	cfg := inventoryFromXML(body)
	if cfg.DestBucket == "" {
		writeError(w, r, http.StatusBadRequest, "InvalidArgument", "destination bucket is required")
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	rec, err := h.Svc.Meta.GetBucketByKey(sk)
	if err != nil {
		mapErr(w, r, err)
		return
	}
	replaced := false
	for i, existing := range rec.InventoryConfigs {
		if existing.ID == cfg.ID {
			cfg.LastRunAt = existing.LastRunAt
			rec.InventoryConfigs[i] = cfg
			replaced = true
			break
		}
	}
	if !replaced {
		if len(rec.InventoryConfigs) >= 1000 {
			writeError(w, r, http.StatusBadRequest, "TooManyConfigurations", "inventory configuration limit reached")
			return
		}
		rec.InventoryConfigs = append(rec.InventoryConfigs, cfg)
	}
	if err := h.Svc.Meta.SetBucketInventory(sk, rec.InventoryConfigs); err != nil {
		mapErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) getBucketInventory(w http.ResponseWriter, r *http.Request, bucket string) {
	creds, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !h.authorize(w, r, creds, bucket, "", "s3:GetInventoryConfiguration") {
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	rec, err := h.Svc.Meta.GetBucketByKey(sk)
	if err != nil {
		mapErr(w, r, err)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		out := listInventoryResultXML{Xmlns: xmlNS}
		for _, cfg := range rec.InventoryConfigs {
			out.InventoryConfiguration = append(out.InventoryConfiguration, inventoryToXML(cfg))
		}
		writeXML(w, http.StatusOK, out)
		return
	}
	for _, cfg := range rec.InventoryConfigs {
		if cfg.ID == id {
			writeXML(w, http.StatusOK, inventoryToXML(cfg))
			return
		}
	}
	writeError(w, r, http.StatusNotFound, "NoSuchConfiguration", "inventory configuration not found")
}

func (h *Handler) deleteBucketInventory(w http.ResponseWriter, r *http.Request, bucket string) {
	creds, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !h.authorize(w, r, creds, bucket, "", "s3:PutInventoryConfiguration") {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "InvalidArgument", "inventory id is required")
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	rec, err := h.Svc.Meta.GetBucketByKey(sk)
	if err != nil {
		mapErr(w, r, err)
		return
	}
	kept := rec.InventoryConfigs[:0]
	found := false
	for _, cfg := range rec.InventoryConfigs {
		if cfg.ID == id {
			found = true
			continue
		}
		kept = append(kept, cfg)
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "NoSuchConfiguration", "inventory configuration not found")
		return
	}
	if err := h.Svc.Meta.SetBucketInventory(sk, kept); err != nil {
		mapErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
