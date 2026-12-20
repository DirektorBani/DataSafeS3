package s3

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/DirektorBani/datasafe/internal/metadata"
)

type ReplicationConfiguration struct {
	XMLName xml.Name             `xml:"ReplicationConfiguration"`
	Xmlns   string               `xml:"xmlns,attr,omitempty"`
	Role    string               `xml:"Role"`
	Rule    []ReplicationRuleXML `xml:"Rule"`
}

type ReplicationRuleXML struct {
	ID                        string                         `xml:"ID,omitempty"`
	Priority                  *int                           `xml:"Priority,omitempty"`
	Prefix                    string                         `xml:"Prefix,omitempty"`
	Filter                    *ReplicationFilterXML          `xml:"Filter,omitempty"`
	Status                    string                         `xml:"Status"`
	Destination               ReplicationDestinationXML      `xml:"Destination"`
	DeleteMarkerReplication   *ReplicationStatusXML          `xml:"DeleteMarkerReplication,omitempty"`
	ExistingObjectReplication *ReplicationStatusXML          `xml:"ExistingObjectReplication,omitempty"`
	SourceSelectionCriteria   *ReplicationSourceSelectionXML `xml:"SourceSelectionCriteria,omitempty"`
}

type ReplicationFilterXML struct {
	Prefix string             `xml:"Prefix,omitempty"`
	Tag    *ReplicationTagXML `xml:"Tag,omitempty"`
	And    *ReplicationAndXML `xml:"And,omitempty"`
}

type ReplicationAndXML struct {
	Prefix string              `xml:"Prefix,omitempty"`
	Tag    []ReplicationTagXML `xml:"Tag,omitempty"`
}

type ReplicationTagXML struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}

type ReplicationDestinationXML struct {
	Bucket       string `xml:"Bucket"`
	Account      string `xml:"Account,omitempty"`
	StorageClass string `xml:"StorageClass,omitempty"`
}

type ReplicationStatusXML struct {
	Status string `xml:"Status"`
}

type ReplicationSourceSelectionXML struct {
	SseKmsEncryptedObjects *ReplicationStatusXML `xml:"SseKmsEncryptedObjects,omitempty"`
	ReplicaModifications   *ReplicationStatusXML `xml:"ReplicaModifications,omitempty"`
}

func parseReplicationXML(raw []byte) (metadata.BucketReplicationConfig, error) {
	var cfg ReplicationConfiguration
	if err := xml.Unmarshal(raw, &cfg); err != nil {
		return metadata.BucketReplicationConfig{}, fmt.Errorf("malformed replication xml")
	}
	if strings.TrimSpace(cfg.Role) == "" {
		return metadata.BucketReplicationConfig{}, fmt.Errorf("Role is required")
	}
	if len(cfg.Rule) == 0 {
		return metadata.BucketReplicationConfig{}, fmt.Errorf("at least one Rule is required")
	}
	out := metadata.BucketReplicationConfig{Role: strings.TrimSpace(cfg.Role)}
	seen := map[string]struct{}{}
	for i, rule := range cfg.Rule {
		parsed, err := parseReplicationRule(rule, i)
		if err != nil {
			return metadata.BucketReplicationConfig{}, err
		}
		if parsed.ID != "" {
			if _, ok := seen[parsed.ID]; ok {
				return metadata.BucketReplicationConfig{}, fmt.Errorf("duplicate rule ID %q", parsed.ID)
			}
			seen[parsed.ID] = struct{}{}
		}
		out.Rules = append(out.Rules, parsed)
	}
	return out, nil
}

func parseReplicationRule(rule ReplicationRuleXML, idx int) (metadata.BucketReplicationRule, error) {
	status := strings.TrimSpace(rule.Status)
	if !strings.EqualFold(status, "Enabled") && !strings.EqualFold(status, "Disabled") {
		return metadata.BucketReplicationRule{}, fmt.Errorf("rule Status must be Enabled or Disabled")
	}
	dest := metadata.ParseDestinationBucket(rule.Destination.Bucket)
	if dest == "" {
		return metadata.BucketReplicationRule{}, fmt.Errorf("Destination.Bucket is required")
	}
	id := strings.TrimSpace(rule.ID)
	if id == "" {
		id = fmt.Sprintf("rule-%d", idx+1)
	}
	prefix := strings.TrimSpace(rule.Prefix)
	tags := map[string]string{}
	if rule.Filter != nil {
		if p := strings.TrimSpace(rule.Filter.Prefix); p != "" {
			prefix = p
		}
		if rule.Filter.Tag != nil {
			if rule.Filter.Tag.Key == "" {
				return metadata.BucketReplicationRule{}, fmt.Errorf("Filter.Tag.Key is required")
			}
			tags[rule.Filter.Tag.Key] = rule.Filter.Tag.Value
		}
		if rule.Filter.And != nil {
			if p := strings.TrimSpace(rule.Filter.And.Prefix); p != "" {
				prefix = p
			}
			for _, tag := range rule.Filter.And.Tag {
				if tag.Key == "" {
					return metadata.BucketReplicationRule{}, fmt.Errorf("Filter.And.Tag.Key is required")
				}
				tags[tag.Key] = tag.Value
			}
		}
	}
	priority := 0
	if rule.Priority != nil {
		priority = *rule.Priority
	}
	deleteMarkers := false
	if rule.DeleteMarkerReplication != nil {
		deleteMarkers = strings.EqualFold(rule.DeleteMarkerReplication.Status, "Enabled")
	}
	existing := false
	if rule.ExistingObjectReplication != nil {
		existing = strings.EqualFold(rule.ExistingObjectReplication.Status, "Enabled")
	}
	if len(tags) == 0 {
		tags = nil
	}
	return metadata.BucketReplicationRule{
		ID:                        id,
		Priority:                  priority,
		Prefix:                    prefix,
		Tags:                      tags,
		Status:                    canonicalEnabled(status),
		DestBucket:                dest,
		DestAccount:               strings.TrimSpace(rule.Destination.Account),
		StorageClass:              strings.TrimSpace(rule.Destination.StorageClass),
		DeleteMarkerReplication:   deleteMarkers,
		ExistingObjectReplication: existing,
	}, nil
}

func canonicalEnabled(status string) string {
	if strings.EqualFold(status, "Enabled") {
		return "Enabled"
	}
	return "Disabled"
}

func replicationConfigToXML(cfg metadata.BucketReplicationConfig) ReplicationConfiguration {
	out := ReplicationConfiguration{Xmlns: xmlNS, Role: cfg.Role}
	for _, rule := range cfg.Rules {
		item := ReplicationRuleXML{
			ID:     rule.ID,
			Status: canonicalEnabled(rule.Status),
			Destination: ReplicationDestinationXML{
				Bucket:       destARN(rule.DestBucket),
				Account:      rule.DestAccount,
				StorageClass: rule.StorageClass,
			},
		}
		if rule.Priority != 0 {
			p := rule.Priority
			item.Priority = &p
		}
		item.Filter = filterToXML(rule.Prefix, rule.Tags)
		dm := "Disabled"
		if rule.DeleteMarkerReplication {
			dm = "Enabled"
		}
		item.DeleteMarkerReplication = &ReplicationStatusXML{Status: dm}
		ex := "Disabled"
		if rule.ExistingObjectReplication {
			ex = "Enabled"
		}
		item.ExistingObjectReplication = &ReplicationStatusXML{Status: ex}
		out.Rule = append(out.Rule, item)
	}
	return out
}

func destARN(bucket string) string {
	if strings.HasPrefix(bucket, "arn:") {
		return bucket
	}
	return "arn:aws:s3:::" + bucket
}

func filterToXML(prefix string, tags map[string]string) *ReplicationFilterXML {
	if prefix == "" && len(tags) == 0 {
		return &ReplicationFilterXML{}
	}
	if prefix != "" && len(tags) == 0 {
		return &ReplicationFilterXML{Prefix: prefix}
	}
	if prefix == "" && len(tags) == 1 {
		for k, v := range tags {
			return &ReplicationFilterXML{Tag: &ReplicationTagXML{Key: k, Value: v}}
		}
	}
	and := &ReplicationAndXML{Prefix: prefix}
	for k, v := range tags {
		and.Tag = append(and.Tag, ReplicationTagXML{Key: k, Value: v})
	}
	return &ReplicationFilterXML{And: and}
}
