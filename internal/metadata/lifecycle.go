package metadata

import (
	"fmt"
	"strings"
	"time"
)

// LifecycleRule is one bucket lifecycle rule. The console still writes the
// legacy prefix/action/expiration_days fields. S3 XML fills Filter and the
// typed action blocks. Normalize copies either shape onto the other.
type LifecycleRule struct {
	ID             string `json:"id"`
	Name           string `json:"name,omitempty"`
	Prefix         string `json:"prefix,omitempty"`
	Action         string `json:"action,omitempty"`
	ExpirationDays int    `json:"expiration_days"`
	Enabled        bool   `json:"enabled"`

	Filter                         *LifecycleFilter                   `json:"filter,omitempty"`
	Expiration                     *LifecycleExpiration               `json:"expiration,omitempty"`
	NoncurrentVersionExpiration    *LifecycleNoncurrentExpiration     `json:"noncurrent_version_expiration,omitempty"`
	NoncurrentVersionTransition    *LifecycleNoncurrentTransitionRule `json:"noncurrent_version_transition,omitempty"`
	Transition                     *LifecycleTransitionRule           `json:"transition,omitempty"`
	AbortIncompleteMultipartUpload *LifecycleAbortUpload              `json:"abort_incomplete_multipart_upload,omitempty"`
}

// LifecycleFilter selects objects by prefix, tags, and size.
type LifecycleFilter struct {
	Prefix                string              `json:"prefix,omitempty"`
	Tag                   *LifecycleTag       `json:"tag,omitempty"`
	And                   *LifecycleFilterAnd `json:"and,omitempty"`
	ObjectSizeGreaterThan *int64              `json:"object_size_greater_than,omitempty"`
	ObjectSizeLessThan    *int64              `json:"object_size_less_than,omitempty"`
}

// LifecycleFilterAnd is the S3 And filter. Every listed predicate must match.
type LifecycleFilterAnd struct {
	Prefix                string         `json:"prefix,omitempty"`
	Tags                  []LifecycleTag `json:"tags,omitempty"`
	ObjectSizeGreaterThan *int64         `json:"object_size_greater_than,omitempty"`
	ObjectSizeLessThan    *int64         `json:"object_size_less_than,omitempty"`
}

// LifecycleTag is one object tag predicate.
type LifecycleTag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// LifecycleExpiration expires the current object version.
type LifecycleExpiration struct {
	Days                      int    `json:"days,omitempty"`
	Date                      string `json:"date,omitempty"`
	ExpiredObjectDeleteMarker bool   `json:"expired_object_delete_marker,omitempty"`
}

// LifecycleNoncurrentExpiration expires noncurrent versions.
type LifecycleNoncurrentExpiration struct {
	NoncurrentDays          int `json:"noncurrent_days"`
	NewerNoncurrentVersions int `json:"newer_noncurrent_versions,omitempty"`
}

// LifecycleTransitionRule changes the storage class of the current version.
type LifecycleTransitionRule struct {
	Days         int    `json:"days,omitempty"`
	Date         string `json:"date,omitempty"`
	StorageClass string `json:"storage_class"`
}

// LifecycleNoncurrentTransitionRule changes the storage class of noncurrent versions.
type LifecycleNoncurrentTransitionRule struct {
	NoncurrentDays          int    `json:"noncurrent_days"`
	NewerNoncurrentVersions int    `json:"newer_noncurrent_versions,omitempty"`
	StorageClass            string `json:"storage_class"`
}

// LifecycleAbortUpload aborts incomplete multipart uploads.
type LifecycleAbortUpload struct {
	DaysAfterInitiation int `json:"days_after_initiation"`
}

// NormalizeLifecycleRule copies legacy console fields onto the typed S3
// blocks and copies typed blocks back onto the legacy fields.
func NormalizeLifecycleRule(r LifecycleRule) LifecycleRule {
	if r.ID == "" {
		r.ID = r.Name
	}
	if r.Name == "" {
		r.Name = r.ID
	}
	if r.Filter == nil && r.Prefix != "" {
		r.Filter = &LifecycleFilter{Prefix: r.Prefix}
	}
	if r.Prefix == "" {
		r.Prefix = r.FilterPrefix()
	}
	action := r.Action
	if action == "" {
		action = LifecycleExpire
	}
	if r.Expiration == nil && r.NoncurrentVersionExpiration == nil && r.AbortIncompleteMultipartUpload == nil && r.Transition == nil && r.NoncurrentVersionTransition == nil {
		switch action {
		case LifecycleAbortMultipart:
			if r.ExpirationDays > 0 {
				r.AbortIncompleteMultipartUpload = &LifecycleAbortUpload{DaysAfterInitiation: r.ExpirationDays}
			}
		case LifecycleExpireNoncurrent:
			if r.ExpirationDays > 0 {
				r.NoncurrentVersionExpiration = &LifecycleNoncurrentExpiration{NoncurrentDays: r.ExpirationDays}
			}
		case LifecycleTransition:
			if r.ExpirationDays > 0 {
				r.Transition = &LifecycleTransitionRule{Days: r.ExpirationDays, StorageClass: StorageClassWarm}
			}
		case LifecycleExpiredObjectDeleteMarker:
			r.Expiration = &LifecycleExpiration{ExpiredObjectDeleteMarker: true}
		default:
			if r.ExpirationDays > 0 {
				r.Expiration = &LifecycleExpiration{Days: r.ExpirationDays}
			}
		}
	}
	if r.ExpirationDays <= 0 {
		switch {
		case r.Expiration != nil && r.Expiration.Days > 0:
			r.ExpirationDays = r.Expiration.Days
			if r.Action == "" {
				r.Action = LifecycleExpire
			}
		case r.NoncurrentVersionExpiration != nil && r.NoncurrentVersionExpiration.NoncurrentDays > 0:
			r.ExpirationDays = r.NoncurrentVersionExpiration.NoncurrentDays
			if r.Action == "" {
				r.Action = LifecycleExpireNoncurrent
			}
		case r.AbortIncompleteMultipartUpload != nil && r.AbortIncompleteMultipartUpload.DaysAfterInitiation > 0:
			r.ExpirationDays = r.AbortIncompleteMultipartUpload.DaysAfterInitiation
			if r.Action == "" {
				r.Action = LifecycleAbortMultipart
			}
		case r.Transition != nil && r.Transition.Days > 0:
			r.ExpirationDays = r.Transition.Days
			if r.Action == "" {
				r.Action = LifecycleTransition
			}
		}
	}
	if r.Action == "" {
		r.Action = LifecycleExpire
	}
	return r
}

// FilterPrefix is the prefix the rule applies to, including a legacy Prefix.
func (r LifecycleRule) FilterPrefix() string {
	if r.Filter != nil {
		if r.Filter.And != nil && r.Filter.And.Prefix != "" {
			return r.Filter.And.Prefix
		}
		if r.Filter.Prefix != "" {
			return r.Filter.Prefix
		}
	}
	return r.Prefix
}

// MatchesObject reports whether the current or noncurrent version matches the filter.
func (r LifecycleRule) MatchesObject(obj ObjectRecord) bool {
	r = NormalizeLifecycleRule(r)
	prefix, tags, gt, lt := r.filterParts()
	if prefix != "" && !strings.HasPrefix(obj.Key, prefix) {
		return false
	}
	for _, tag := range tags {
		if obj.Tags[tag.Key] != tag.Value {
			return false
		}
	}
	if gt != nil && obj.Size <= *gt {
		return false
	}
	if lt != nil && obj.Size >= *lt {
		return false
	}
	return true
}

// MatchesMultipart reports whether an incomplete upload matches. Tag and size
// filters do not apply to AbortIncompleteMultipartUpload.
func (r LifecycleRule) MatchesMultipart(key string) bool {
	prefix := NormalizeLifecycleRule(r).FilterPrefix()
	return prefix == "" || strings.HasPrefix(key, prefix)
}

func (r LifecycleRule) filterParts() (prefix string, tags []LifecycleTag, gt, lt *int64) {
	if r.Filter == nil {
		return r.Prefix, nil, nil, nil
	}
	if r.Filter.And != nil {
		and := r.Filter.And
		return and.Prefix, and.Tags, and.ObjectSizeGreaterThan, and.ObjectSizeLessThan
	}
	if r.Filter.Tag != nil {
		tags = []LifecycleTag{*r.Filter.Tag}
	}
	return r.Filter.Prefix, tags, r.Filter.ObjectSizeGreaterThan, r.Filter.ObjectSizeLessThan
}

// ValidateLifecycleRules rejects a rule that cannot be stored or executed.
func ValidateLifecycleRules(rules []LifecycleRule) error {
	seen := map[string]struct{}{}
	for i, raw := range rules {
		r := NormalizeLifecycleRule(raw)
		if r.ID == "" {
			return fmt.Errorf("lifecycle rule %d: id required", i+1)
		}
		if _, ok := seen[r.ID]; ok {
			return fmt.Errorf("lifecycle rule id %q is duplicated", r.ID)
		}
		seen[r.ID] = struct{}{}
		if err := validateLifecycleFilter(r); err != nil {
			return err
		}
		if !r.hasAction() {
			return fmt.Errorf("lifecycle rule %q: at least one action is required", r.ID)
		}
		if r.AbortIncompleteMultipartUpload != nil && r.hasTagOrSizeFilter() {
			return fmt.Errorf("lifecycle rule %q: AbortIncompleteMultipartUpload cannot use tag or size filters", r.ID)
		}
		if r.Expiration != nil && r.Expiration.ExpiredObjectDeleteMarker && r.hasTagOrSizeFilter() {
			return fmt.Errorf("lifecycle rule %q: ExpiredObjectDeleteMarker cannot use tag or size filters", r.ID)
		}
		if r.Expiration != nil {
			exp := r.Expiration
			if exp.ExpiredObjectDeleteMarker && (exp.Days > 0 || exp.Date != "") {
				return fmt.Errorf("lifecycle rule %q: ExpiredObjectDeleteMarker cannot be combined with Days or Date", r.ID)
			}
			if exp.Days < 0 {
				return fmt.Errorf("lifecycle rule %q: expiration days must be positive", r.ID)
			}
			if exp.Days == 0 && exp.Date == "" && !exp.ExpiredObjectDeleteMarker {
				return fmt.Errorf("lifecycle rule %q: expiration needs Days, Date, or ExpiredObjectDeleteMarker", r.ID)
			}
			if exp.Date != "" {
				if _, err := parseLifecycleDate(exp.Date); err != nil {
					return fmt.Errorf("lifecycle rule %q: invalid expiration date", r.ID)
				}
			}
		}
		if r.NoncurrentVersionExpiration != nil && r.NoncurrentVersionExpiration.NoncurrentDays < 1 {
			return fmt.Errorf("lifecycle rule %q: NoncurrentDays must be at least 1", r.ID)
		}
		if r.AbortIncompleteMultipartUpload != nil && r.AbortIncompleteMultipartUpload.DaysAfterInitiation < 1 {
			return fmt.Errorf("lifecycle rule %q: DaysAfterInitiation must be at least 1", r.ID)
		}
		if r.Transition != nil {
			if err := validateLifecycleTransition(r.ID, r.Transition.Days, r.Transition.Date, r.Transition.StorageClass); err != nil {
				return err
			}
		}
		if r.NoncurrentVersionTransition != nil {
			if r.NoncurrentVersionTransition.NoncurrentDays < 1 {
				return fmt.Errorf("lifecycle rule %q: NoncurrentDays must be at least 1", r.ID)
			}
			if CanonicalStorageClass(r.NoncurrentVersionTransition.StorageClass) == "" {
				return fmt.Errorf("lifecycle rule %q: unsupported transition storage class", r.ID)
			}
		}
	}
	return nil
}

func (r LifecycleRule) hasAction() bool {
	return r.Expiration != nil || r.NoncurrentVersionExpiration != nil || r.Transition != nil || r.NoncurrentVersionTransition != nil || r.AbortIncompleteMultipartUpload != nil
}

func (r LifecycleRule) hasTagOrSizeFilter() bool {
	if r.Filter == nil {
		return false
	}
	if r.Filter.Tag != nil || r.Filter.ObjectSizeGreaterThan != nil || r.Filter.ObjectSizeLessThan != nil {
		return true
	}
	if r.Filter.And != nil {
		return len(r.Filter.And.Tags) > 0 || r.Filter.And.ObjectSizeGreaterThan != nil || r.Filter.And.ObjectSizeLessThan != nil
	}
	return false
}

func validateLifecycleFilter(r LifecycleRule) error {
	if r.Filter == nil {
		return nil
	}
	f := r.Filter
	n := 0
	if f.Prefix != "" {
		n++
	}
	if f.Tag != nil {
		n++
		if f.Tag.Key == "" {
			return fmt.Errorf("lifecycle rule %q: tag key required", r.ID)
		}
	}
	if f.ObjectSizeGreaterThan != nil {
		n++
	}
	if f.ObjectSizeLessThan != nil {
		n++
	}
	if f.And != nil {
		if n > 0 {
			return fmt.Errorf("lifecycle rule %q: Filter And cannot be combined with sibling predicates", r.ID)
		}
		and := f.And
		preds := 0
		if and.Prefix != "" {
			preds++
		}
		preds += len(and.Tags)
		if and.ObjectSizeGreaterThan != nil {
			preds++
		}
		if and.ObjectSizeLessThan != nil {
			preds++
		}
		if preds < 2 {
			return fmt.Errorf("lifecycle rule %q: Filter And needs at least two predicates", r.ID)
		}
		for _, tag := range and.Tags {
			if tag.Key == "" {
				return fmt.Errorf("lifecycle rule %q: tag key required", r.ID)
			}
		}
		if and.ObjectSizeGreaterThan != nil && and.ObjectSizeLessThan != nil && *and.ObjectSizeGreaterThan >= *and.ObjectSizeLessThan {
			return fmt.Errorf("lifecycle rule %q: ObjectSizeGreaterThan must be less than ObjectSizeLessThan", r.ID)
		}
		return nil
	}
	if n > 1 {
		return fmt.Errorf("lifecycle rule %q: multiple filter predicates require And", r.ID)
	}
	return nil
}

func validateLifecycleTransition(id string, days int, date, class string) error {
	if days < 1 && date == "" {
		return fmt.Errorf("lifecycle rule %q: transition needs Days or Date", id)
	}
	if date != "" {
		if _, err := parseLifecycleDate(date); err != nil {
			return fmt.Errorf("lifecycle rule %q: invalid transition date", id)
		}
	}
	if CanonicalStorageClass(class) == "" {
		return fmt.Errorf("lifecycle rule %q: unsupported transition storage class", id)
	}
	return nil
}

func parseLifecycleDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid date")
}

// LifecycleDateReached reports whether a Days or Date threshold has passed.
func LifecycleDateReached(now, stamp time.Time, days int, date string) bool {
	if date != "" {
		t, err := parseLifecycleDate(date)
		return err == nil && !now.Before(t)
	}
	if days < 1 {
		return false
	}
	return stamp.Before(now.Add(-time.Duration(days) * 24 * time.Hour))
}

// CanonicalStorageClass maps S3 and admin class names onto hot, warm, or cold.
func CanonicalStorageClass(class string) string {
	switch strings.ToLower(strings.TrimSpace(class)) {
	case StorageClassHot, "standard", "":
		if strings.TrimSpace(class) == "" {
			return ""
		}
		return StorageClassHot
	case StorageClassWarm, "standard_ia", "ia":
		return StorageClassWarm
	case StorageClassCold, "glacier":
		return StorageClassCold
	default:
		return ""
	}
}

// LifecycleTransitionAllowed reports whether lifecycle may move from -> to.
func LifecycleTransitionAllowed(from, to string) bool {
	from = CanonicalStorageClass(from)
	if from == "" {
		from = StorageClassHot
	}
	to = CanonicalStorageClass(to)
	switch from {
	case StorageClassHot:
		return to == StorageClassWarm || to == StorageClassCold
	case StorageClassWarm:
		return to == StorageClassCold
	default:
		return false
	}
}
