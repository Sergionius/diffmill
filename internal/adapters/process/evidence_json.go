package process

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

type evidenceInput struct {
	Version  int    `json:"version"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

func marshalEvidenceInput(check engine.CheckResult) ([]byte, error) {
	data, err := json.Marshal(evidenceInput{Version: domain.EvidenceVersion, ExitCode: check.ExitCode, Stdout: check.Stdout, Stderr: check.Stderr})
	if err != nil {
		return nil, fmt.Errorf("marshal processor input: %w", err)
	}
	if len(data) > domain.EvidenceMaxDocumentBytes {
		return nil, errors.New("processor input exceeds document limit")
	}
	return data, nil
}

type evidenceReportWire struct {
	Version  *int                `json:"version"`
	Complete *bool               `json:"complete"`
	Items    *[]evidenceItemWire `json:"items"`
}
type evidenceItemWire struct {
	ID     *string              `json:"id"`
	Status *string              `json:"status"`
	Issues *[]evidenceIssueWire `json:"issues"`
}
type evidenceIssueWire struct {
	ID          *string `json:"id"`
	Fingerprint *string `json:"fingerprint"`
}

func decodeEvidenceReport(raw string, exitCode int) (domain.EvidenceReport, error) {
	data := []byte(raw)
	if len(data) == 0 || len(data) > domain.EvidenceMaxDocumentBytes {
		return domain.EvidenceReport{}, errors.New("invalid processor report size")
	}
	if !utf8.Valid(data) {
		return domain.EvidenceReport{}, errors.New("processor report is not valid UTF-8")
	}
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return domain.EvidenceReport{}, fmt.Errorf("invalid processor report: %w", err)
	}
	if err := rejectUnknownEvidenceKeys(data); err != nil {
		return domain.EvidenceReport{}, fmt.Errorf("invalid processor report: %w", err)
	}
	var wire evidenceReportWire
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return domain.EvidenceReport{}, fmt.Errorf("invalid processor report: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return domain.EvidenceReport{}, errors.New("invalid processor report: multiple JSON documents")
		}
		return domain.EvidenceReport{}, errors.New("invalid processor report: trailing data")
	}
	if wire.Version == nil || wire.Complete == nil || wire.Items == nil {
		return domain.EvidenceReport{}, errors.New("invalid processor report: required fields missing or null")
	}
	report := domain.EvidenceReport{Version: *wire.Version, Complete: *wire.Complete, Items: make([]domain.EvidenceItem, len(*wire.Items))}
	for i, item := range *wire.Items {
		if item.ID == nil || item.Status == nil || item.Issues == nil {
			return domain.EvidenceReport{}, fmt.Errorf("invalid processor report: item %d has missing or null fields", i)
		}
		report.Items[i] = domain.EvidenceItem{ID: *item.ID, Status: domain.EvidenceStatus(*item.Status), Issues: make([]domain.EvidenceIssue, len(*item.Issues))}
		for j, issue := range *item.Issues {
			if issue.ID == nil || issue.Fingerprint == nil {
				return domain.EvidenceReport{}, fmt.Errorf("invalid processor report: issue %d in item %d has missing or null fields", j, i)
			}
			report.Items[i].Issues[j] = domain.EvidenceIssue{ID: *issue.ID, Fingerprint: *issue.Fingerprint}
		}
	}
	if err := domain.ValidateEvidenceReport(report, exitCode); err != nil {
		return domain.EvidenceReport{}, err
	}
	return report, nil
}

// rejectDuplicateJSONKeys walks every JSON object. encoding/json otherwise
// accepts duplicate keys and silently keeps the last value.
func rejectUnknownEvidenceKeys(data []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return err
	}
	if err := checkEvidenceKeys(root, "version", "complete", "items"); err != nil {
		return err
	}
	items, ok := root["items"]
	if !ok || string(items) == "null" {
		return nil
	}
	var rawItems []map[string]json.RawMessage
	if err := json.Unmarshal(items, &rawItems); err != nil {
		return nil // the typed decoder reports the useful type error
	}
	for _, item := range rawItems {
		if err := checkEvidenceKeys(item, "id", "status", "issues"); err != nil {
			return err
		}
		issues, ok := item["issues"]
		if !ok || string(issues) == "null" {
			continue
		}
		var rawIssues []map[string]json.RawMessage
		if err := json.Unmarshal(issues, &rawIssues); err != nil {
			continue
		}
		for _, issue := range rawIssues {
			if err := checkEvidenceKeys(issue, "id", "fingerprint"); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkEvidenceKeys(object map[string]json.RawMessage, allowed ...string) error {
	set := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		set[key] = struct{}{}
	}
	for key := range object {
		if _, ok := set[key]; !ok {
			return fmt.Errorf("unknown field %q", key)
		}
	}
	return nil
}

func rejectDuplicateJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := walkJSONValue(decoder, 0); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("multiple JSON values")
	}
	return nil
}

func walkJSONValue(decoder *json.Decoder, depth int) error {
	if depth > 64 {
		return errors.New("JSON nesting exceeds limit")
	}
	tok, err := decoder.Token()
	if err != nil {
		return err
	}
	if delim, ok := tok.(json.Delim); ok {
		switch delim {
		case '{':
			seen := map[string]struct{}{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok {
					return errors.New("object key is not a string")
				}
				if _, ok := seen[name]; ok {
					return fmt.Errorf("duplicate JSON key %q", name)
				}
				seen[name] = struct{}{}
				if err := walkJSONValue(decoder, depth+1); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := walkJSONValue(decoder, depth+1); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		}
	}
	return nil
}
