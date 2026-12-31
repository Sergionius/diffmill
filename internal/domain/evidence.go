package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

const EvidenceVersion = 1

const (
	EvidenceMaxDocumentBytes = 4 << 20
	EvidenceMaxItems         = 100_000
	EvidenceMaxIssues        = 500_000
	EvidenceMaxIdentifier    = 4 << 10
	EvidenceMaxFingerprint   = 16 << 10
)

type EvidenceStatus string

const (
	EvidencePassed  EvidenceStatus = "passed"
	EvidenceFailed  EvidenceStatus = "failed"
	EvidenceSkipped EvidenceStatus = "skipped"
)

type EvidenceIssue struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
}

type EvidenceItem struct {
	ID     string          `json:"id"`
	Status EvidenceStatus  `json:"status"`
	Issues []EvidenceIssue `json:"issues"`
}

type EvidenceReport struct {
	Version  int            `json:"version"`
	Complete bool           `json:"complete"`
	Items    []EvidenceItem `json:"items"`
}

type EvidenceIssueIdentity struct {
	ItemID      string `json:"item_id"`
	IssueID     string `json:"issue_id"`
	Fingerprint string `json:"fingerprint"`
}

type EvidenceComparisonKind string

const (
	EvidencePassedResult  EvidenceComparisonKind = "passed"
	EvidenceBaselineOnly  EvidenceComparisonKind = "baseline_only"
	EvidenceRegression    EvidenceComparisonKind = "regression"
	EvidenceCoverageLoss  EvidenceComparisonKind = "coverage_loss"
	EvidenceSkippedResult EvidenceComparisonKind = "skipped"
)

type EvidenceComparison struct {
	Kind             EvidenceComparisonKind
	BaselineItems    []string
	CurrentItems     []string
	MissingItems     []string
	ExistingIssues   []EvidenceIssueIdentity
	NewIssues        []EvidenceIssueIdentity
	ResolvedIssues   []EvidenceIssueIdentity
	BaselineExitCode int
	CurrentExitCode  int
}

func (c EvidenceComparison) HasBaselineIssues() bool { return len(c.ExistingIssues) > 0 }

func ValidateEvidenceReport(report EvidenceReport, exitCode int) error {
	if err := validateEvidenceShape(report); err != nil {
		return err
	}
	if report.Version != EvidenceVersion {
		return fmt.Errorf("unsupported evidence version %d", report.Version)
	}
	if !report.Complete {
		return errors.New("evidence report is incomplete")
	}
	if len(report.Items) == 0 || len(report.Items) > EvidenceMaxItems {
		return errors.New("invalid evidence item count")
	}
	seenItems := make(map[string]struct{}, len(report.Items))
	issueCount := 0
	hasExecuted := false
	for _, item := range report.Items {
		if err := validEvidenceString(item.ID, EvidenceMaxIdentifier, "item id"); err != nil {
			return err
		}
		if _, ok := seenItems[item.ID]; ok {
			return fmt.Errorf("duplicate item id %q", item.ID)
		}
		seenItems[item.ID] = struct{}{}
		if item.Status != EvidencePassed && item.Status != EvidenceFailed && item.Status != EvidenceSkipped {
			return fmt.Errorf("unknown item status %q", item.Status)
		}
		if item.Status != EvidenceFailed && len(item.Issues) != 0 {
			return fmt.Errorf("item %q has issues with status %q", item.ID, item.Status)
		}
		if item.Status != EvidenceSkipped {
			hasExecuted = true
		}
		if len(item.Issues) > EvidenceMaxIssues || issueCount > EvidenceMaxIssues-len(item.Issues) {
			return errors.New("invalid evidence issue count")
		}
		seenIssues := make(map[string]struct{}, len(item.Issues))
		for _, issue := range item.Issues {
			if err := validEvidenceString(issue.ID, EvidenceMaxIdentifier, "issue id"); err != nil {
				return err
			}
			if err := validEvidenceString(issue.Fingerprint, EvidenceMaxFingerprint, "issue fingerprint"); err != nil {
				return err
			}
			key := issue.ID + "\x00" + issue.Fingerprint
			if _, ok := seenIssues[key]; ok {
				return fmt.Errorf("duplicate issue in item %q", item.ID)
			}
			seenIssues[key] = struct{}{}
		}
		issueCount += len(item.Issues)
		if item.Status == EvidenceFailed && len(item.Issues) == 0 {
			return fmt.Errorf("failed item %q has no issues", item.ID)
		}
	}
	if !hasExecuted {
		return errors.New("evidence report has no executed items")
	}
	if exitCode == 0 {
		for _, item := range report.Items {
			if item.Status == EvidenceFailed {
				return errors.New("zero exit code has failed items")
			}
		}
	} else {
		hasFailure := false
		for _, item := range report.Items {
			if item.Status == EvidenceFailed && len(item.Issues) > 0 {
				hasFailure = true
				break
			}
		}
		if !hasFailure {
			return errors.New("non-zero exit code has no confirmed errors")
		}
	}
	return nil
}

func validateEvidenceShape(report EvidenceReport) error {
	if report.Version != EvidenceVersion {
		return fmt.Errorf("unsupported evidence version %d", report.Version)
	}
	if !report.Complete {
		return errors.New("evidence report is incomplete")
	}
	if len(report.Items) == 0 || len(report.Items) > EvidenceMaxItems {
		return errors.New("invalid evidence item count")
	}
	seen := map[string]struct{}{}
	count := 0
	for _, item := range report.Items {
		if err := validEvidenceString(item.ID, EvidenceMaxIdentifier, "item id"); err != nil {
			return err
		}
		if _, ok := seen[item.ID]; ok {
			return fmt.Errorf("duplicate item id %q", item.ID)
		}
		seen[item.ID] = struct{}{}
		if item.Status != EvidencePassed && item.Status != EvidenceFailed && item.Status != EvidenceSkipped {
			return fmt.Errorf("unknown item status %q", item.Status)
		}
		if item.Status != EvidenceFailed && len(item.Issues) != 0 {
			return fmt.Errorf("item %q has issues with status %q", item.ID, item.Status)
		}
		if len(item.Issues) > EvidenceMaxIssues || count > EvidenceMaxIssues-len(item.Issues) {
			return errors.New("invalid evidence issue count")
		}
		issues := map[string]struct{}{}
		for _, issue := range item.Issues {
			if err := validEvidenceString(issue.ID, EvidenceMaxIdentifier, "issue id"); err != nil {
				return err
			}
			if err := validEvidenceString(issue.Fingerprint, EvidenceMaxFingerprint, "issue fingerprint"); err != nil {
				return err
			}
			key := issue.ID + "\\x00" + issue.Fingerprint
			if _, ok := issues[key]; ok {
				return fmt.Errorf("duplicate issue in item %q", item.ID)
			}
			issues[key] = struct{}{}
		}
		if item.Status == EvidenceFailed && len(item.Issues) == 0 {
			return fmt.Errorf("failed item %q has no issues", item.ID)
		}
		count += len(item.Issues)
	}
	return nil
}

func validEvidenceString(value string, limit int, name string) error {
	if value == "" || len(value) > limit || !utf8.ValidString(value) || strings.TrimSpace(value) == "" {
		return fmt.Errorf("invalid %s", name)
	}
	return nil
}

func EvidenceDigest(report EvidenceReport) (string, error) {
	if err := validateEvidenceShape(report); err != nil {
		return "", err
	}
	data, err := canonicalEvidenceJSON(report)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func canonicalEvidenceJSON(report EvidenceReport) ([]byte, error) {
	items := append([]EvidenceItem(nil), report.Items...)
	for i := range items {
		items[i].Issues = append([]EvidenceIssue(nil), items[i].Issues...)
		sort.Slice(items[i].Issues, func(a, b int) bool {
			if items[i].Issues[a].ID != items[i].Issues[b].ID {
				return items[i].Issues[a].ID < items[i].Issues[b].ID
			}
			return items[i].Issues[a].Fingerprint < items[i].Issues[b].Fingerprint
		})
	}
	sort.Slice(items, func(a, b int) bool { return items[a].ID < items[b].ID })
	return json.Marshal(EvidenceReport{Version: report.Version, Complete: report.Complete, Items: items})
}

func CompareEvidence(baseline, current EvidenceReport, baselineExit, currentExit int) (EvidenceComparison, error) {
	if err := ValidateEvidenceReport(baseline, baselineExit); err != nil {
		return EvidenceComparison{}, fmt.Errorf("invalid baseline evidence: %w", err)
	}
	if err := ValidateEvidenceReport(current, currentExit); err != nil {
		return EvidenceComparison{}, fmt.Errorf("invalid current evidence: %w", err)
	}
	result := EvidenceComparison{BaselineExitCode: baselineExit, CurrentExitCode: currentExit}
	baseItems, currentItems := itemMaps(baseline), itemMaps(current)
	for id, item := range baseItems {
		if item.Status != EvidenceSkipped {
			result.BaselineItems = append(result.BaselineItems, id)
		}
	}
	for id, item := range currentItems {
		if item.Status != EvidenceSkipped {
			result.CurrentItems = append(result.CurrentItems, id)
		}
	}
	sort.Strings(result.BaselineItems)
	sort.Strings(result.CurrentItems)
	for _, id := range result.BaselineItems {
		if _, ok := currentItems[id]; !ok || currentItems[id].Status == EvidenceSkipped {
			result.MissingItems = append(result.MissingItems, id)
		}
	}
	baseIssues, curIssues := issueMaps(baseItems), issueMaps(currentItems)
	for key, issue := range curIssues {
		if _, ok := baseIssues[key]; ok {
			result.ExistingIssues = append(result.ExistingIssues, issue)
		} else {
			result.NewIssues = append(result.NewIssues, issue)
		}
	}
	for key, issue := range baseIssues {
		item, present := currentItems[issue.ItemID]
		if _, ok := curIssues[key]; !ok && present && item.Status != EvidenceSkipped {
			result.ResolvedIssues = append(result.ResolvedIssues, issue)
		}
	}
	sortIssueIdentities(result.ExistingIssues)
	sortIssueIdentities(result.NewIssues)
	sortIssueIdentities(result.ResolvedIssues)
	if len(result.NewIssues) > 0 {
		result.Kind = EvidenceRegression
	} else if len(result.MissingItems) > 0 {
		result.Kind = EvidenceCoverageLoss
	} else if currentExit == 0 {
		result.Kind = EvidencePassedResult
	} else {
		result.Kind = EvidenceBaselineOnly
	}
	return result, nil
}

func itemMaps(report EvidenceReport) map[string]EvidenceItem {
	out := make(map[string]EvidenceItem, len(report.Items))
	for _, item := range report.Items {
		out[item.ID] = item
	}
	return out
}
func issueMaps(items map[string]EvidenceItem) map[string]EvidenceIssueIdentity {
	out := map[string]EvidenceIssueIdentity{}
	for _, item := range items {
		for _, issue := range item.Issues {
			identity := EvidenceIssueIdentity{ItemID: item.ID, IssueID: issue.ID, Fingerprint: issue.Fingerprint}
			out[item.ID+"\x00"+issue.ID+"\x00"+issue.Fingerprint] = identity
		}
	}
	return out
}
func sortIssueIdentities(values []EvidenceIssueIdentity) {
	sort.Slice(values, func(a, b int) bool {
		if values[a].ItemID != values[b].ItemID {
			return values[a].ItemID < values[b].ItemID
		}
		if values[a].IssueID != values[b].IssueID {
			return values[a].IssueID < values[b].IssueID
		}
		return values[a].Fingerprint < values[b].Fingerprint
	})
}
