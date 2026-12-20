package metadata

import "testing"

func TestNormalizeLegacyLifecycleRule(t *testing.T) {
	r := NormalizeLifecycleRule(LifecycleRule{ID: "abort", Action: LifecycleAbortMultipart, ExpirationDays: 7, Enabled: true, Prefix: "tmp/"})
	if r.AbortIncompleteMultipartUpload == nil || r.AbortIncompleteMultipartUpload.DaysAfterInitiation != 7 {
		t.Fatalf("abort: %+v", r.AbortIncompleteMultipartUpload)
	}
	if r.FilterPrefix() != "tmp/" {
		t.Fatalf("prefix %q", r.FilterPrefix())
	}
}

func TestLifecycleFilterMatch(t *testing.T) {
	gt := int64(10)
	lt := int64(100)
	rule := LifecycleRule{
		ID:      "f",
		Enabled: true,
		Filter: &LifecycleFilter{And: &LifecycleFilterAnd{
			Prefix:                "logs/",
			Tags:                  []LifecycleTag{{Key: "env", Value: "prod"}},
			ObjectSizeGreaterThan: &gt,
			ObjectSizeLessThan:    &lt,
		}},
		Expiration: &LifecycleExpiration{Days: 1},
	}
	ok := ObjectRecord{Key: "logs/a", Size: 50, Tags: map[string]string{"env": "prod"}}
	if !rule.MatchesObject(ok) {
		t.Fatal("expected match")
	}
	if rule.MatchesObject(ObjectRecord{Key: "logs/a", Size: 5, Tags: map[string]string{"env": "prod"}}) {
		t.Fatal("size should miss")
	}
	if rule.MatchesObject(ObjectRecord{Key: "other/a", Size: 50, Tags: map[string]string{"env": "prod"}}) {
		t.Fatal("prefix should miss")
	}
}

func TestValidateLifecycleRules(t *testing.T) {
	if err := ValidateLifecycleRules([]LifecycleRule{{
		ID: "ok", Enabled: true,
		Expiration: &LifecycleExpiration{Days: 3},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLifecycleRules([]LifecycleRule{{ID: "empty", Enabled: true}}); err == nil {
		t.Fatal("expected error")
	}
}
