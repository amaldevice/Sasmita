package genui

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
)

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	bindPattern = regexp.MustCompile(`^state\.[A-Za-z0-9_-]{1,64}$`)
	dataPattern = regexp.MustCompile(`^data\.[A-Za-z0-9_-]{1,64}$`)
	artifactURI = regexp.MustCompile(`^artifact://[A-Za-z0-9_-]{1,128}$`)
)

// approvedComponents is the entire Tier 1 catalog. Anything else fails closed.
var approvedComponents = map[string]bool{
	"chart": true, "table": true, "mermaid": true, "kpi": true, "math": true,
	"slider": true, "tabs": true, "toggle": true,
	"callout": true, "evidence_strip": true, "timeline": true,
	"follow_ups": true, "guided_form": true,
	"map": true, "quote_check": true,
}

var controlComponents = map[string]bool{
	"slider": true, "tabs": true, "toggle": true,
}

func fail(reason string) Result { return Result{Reason: reason} }

// Validate parses and checks a raw UI block spec. A rejected spec is never
// partially rendered: the caller receives a short reason for a text fallback.
func Validate(raw json.RawMessage) Result {
	if len(raw) > MaxSpecBytes {
		return fail(fmt.Sprintf("UI spec payload exceeds %d KB", MaxSpecBytes>>10))
	}
	var spec Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return fail("invalid UI spec: " + shortJSONError(err))
	}
	if spec.SchemaVersion != SchemaVersion {
		return fail(fmt.Sprintf("unknown schema version %q", spec.SchemaVersion))
	}
	if !idPattern.MatchString(spec.BlockID) {
		return fail("invalid blockId")
	}
	if strings.TrimSpace(spec.Summary) == "" {
		return fail("UI block requires a summary")
	}
	switch spec.Kind {
	case "", "static", "interactive":
	default:
		return fail(fmt.Sprintf("unknown block kind %q", spec.Kind))
	}
	switch spec.Layout.Mode {
	case "", "inline", "two-column", "left", "right":
	default:
		return fail(fmt.Sprintf("unknown layout mode %q", spec.Layout.Mode))
	}
	if len(spec.Actions) > 0 {
		return fail("actions are not supported in Tier 1 UI blocks")
	}
	if len(spec.Components) == 0 {
		return fail("UI block requires at least one component")
	}
	if len(spec.Components) > MaxComponents {
		return fail(fmt.Sprintf("too many components (max %d)", MaxComponents))
	}
	for key, ref := range spec.Data {
		if !idPattern.MatchString(key) {
			return fail(fmt.Sprintf("invalid data key %q", key))
		}
		if ref.Source != "" && !artifactURI.MatchString(ref.Source) {
			return fail(fmt.Sprintf("data %q source is not an opaque artifact reference", key))
		}
	}

	seen := make(map[string]bool, len(spec.Components))
	controls := 0
	for i := range spec.Components {
		c := &spec.Components[i]
		if !approvedComponents[c.Type] {
			return fail(fmt.Sprintf("unknown component type %q", c.Type))
		}
		if !idPattern.MatchString(c.ID) || seen[c.ID] {
			if !idPattern.MatchString(c.ID) {
				return fail(fmt.Sprintf("invalid component id %q", c.ID))
			}
			return fail(fmt.Sprintf("duplicate component id %q", c.ID))
		}
		seen[c.ID] = true

		if c.Bind != "" {
			key, ok := stateKey(c.Bind)
			if !ok {
				return fail(fmt.Sprintf("binding %q must reference state.<key>", c.Bind))
			}
			if _, ok := spec.State[key]; !ok {
				return fail(fmt.Sprintf("binding %q is not declared in state", c.Bind))
			}
		}
		if c.DataRef != "" {
			key, ok := dataKey(c.DataRef)
			if !ok {
				return fail(fmt.Sprintf("dataRef %q must reference data.<key>", c.DataRef))
			}
			if _, ok := spec.Data[key]; !ok {
				return fail(fmt.Sprintf("dataRef %q is not declared in data", c.DataRef))
			}
		}
		if controlComponents[c.Type] {
			controls++
			if c.Bind == "" {
				return fail(fmt.Sprintf("%s requires a state binding", c.Type))
			}
			switch c.Type {
			case "tabs":
				if len(c.Options) < 2 || len(c.Options) > 20 {
					return fail("tabs require 2 to 20 options")
				}
			case "slider":
				if c.Min == nil || c.Max == nil || *c.Min >= *c.Max {
					return fail("slider requires min < max")
				}
				if c.Step != nil && *c.Step <= 0 {
					return fail("slider requires a positive step")
				}
			}
		}

		if narrativeReason := validateNarrative(c); narrativeReason != "" {
			return fail(narrativeReason)
		}
		if quotaReason := checkQuotas(c); quotaReason != "" {
			return fail(quotaReason)
		}
	}
	if controls > MaxControls {
		return fail(fmt.Sprintf("too many interactive controls (max %d)", MaxControls))
	}
	return Result{OK: true, Spec: spec}
}

func validateNarrative(c *Component) string {
	switch c.Type {
	case "callout":
		if strings.TrimSpace(c.Source) == "" {
			return "callout requires source text"
		}
		if len(c.Source) > MaxCalloutBytes {
			return fmt.Sprintf("callout source exceeds %d bytes", MaxCalloutBytes)
		}
		if c.Tone != "" && c.Tone != "info" && c.Tone != "warning" && c.Tone != "critical" {
			return "callout tone must be info, warning, or critical"
		}
	case "evidence_strip":
		if len(c.Values) == 0 {
			return "evidence_strip requires at least one source item"
		}
		if len(c.Values) > MaxEvidenceItems {
			return fmt.Sprintf("evidence_strip items exceed %d", MaxEvidenceItems)
		}
		for _, raw := range c.Values {
			var item struct {
				Source string `json:"source"`
				Title  string `json:"title"`
				Label  string `json:"label"`
			}
			if err := json.Unmarshal(raw, &item); err != nil {
				return "evidence_strip items must be objects"
			}
			if strings.TrimSpace(item.Source) == "" && strings.TrimSpace(item.Title) == "" && strings.TrimSpace(item.Label) == "" {
				return "evidence_strip item missing source"
			}
		}
	case "timeline":
		if len(c.Values) == 0 {
			return "timeline requires at least one step"
		}
		if len(c.Values) > MaxTimelineItems {
			return fmt.Sprintf("timeline items exceed %d", MaxTimelineItems)
		}
		for _, raw := range c.Values {
			var step struct {
				Label  string `json:"label"`
				Title  string `json:"title"`
				Status string `json:"status"`
			}
			if err := json.Unmarshal(raw, &step); err != nil {
				return "timeline steps must be objects"
			}
			if strings.TrimSpace(step.Label) == "" && strings.TrimSpace(step.Title) == "" {
				return "timeline step missing label"
			}
			if step.Status != "" && step.Status != "done" && step.Status != "current" && step.Status != "pending" {
				return "timeline step status must be done, current, or pending"
			}
		}
	case "follow_ups":
		if len(c.Values) < MinFollowUpActions || len(c.Values) > MaxFollowUpActions {
			return fmt.Sprintf("follow_ups requires %d to %d actions", MinFollowUpActions, MaxFollowUpActions)
		}
		for _, raw := range c.Values {
			var action struct {
				Label  string `json:"label"`
				Title  string `json:"title"`
				Prompt string `json:"prompt"`
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(raw, &action); err != nil {
				return "follow_ups items must be objects"
			}
			label := strings.TrimSpace(action.Label)
			if label == "" {
				label = strings.TrimSpace(action.Title)
			}
			if label == "" {
				return "follow_ups action missing label"
			}
			if len(label) > MaxActionTextBytes || len(action.Prompt) > MaxActionTextBytes || len(action.Detail) > MaxActionTextBytes {
				return fmt.Sprintf("follow_ups text exceeds %d bytes", MaxActionTextBytes)
			}
		}
	case "guided_form":
		if len(c.Source) > MaxActionTextBytes {
			return fmt.Sprintf("guided_form prompt exceeds %d bytes", MaxActionTextBytes)
		}
		if len(c.Values) == 0 || len(c.Values) > MaxFormFields {
			return fmt.Sprintf("guided_form requires 1 to %d fields", MaxFormFields)
		}
		seenFields := make(map[string]bool, len(c.Values))
		for _, raw := range c.Values {
			var field struct {
				ID          string   `json:"id"`
				Label       string   `json:"label"`
				Kind        string   `json:"kind"`
				Placeholder string   `json:"placeholder"`
				Options     []string `json:"options"`
				Min         *float64 `json:"min"`
				Max         *float64 `json:"max"`
				Step        *float64 `json:"step"`
			}
			if err := json.Unmarshal(raw, &field); err != nil {
				return "guided_form fields must be objects"
			}
			if !idPattern.MatchString(field.ID) || seenFields[field.ID] {
				if seenFields[field.ID] {
					return fmt.Sprintf("duplicate guided_form field id %q", field.ID)
				}
				return fmt.Sprintf("invalid guided_form field id %q", field.ID)
			}
			seenFields[field.ID] = true
			if strings.TrimSpace(field.Label) == "" {
				return "guided_form field missing label"
			}
			if len(field.Label) > MaxActionTextBytes || len(field.Placeholder) > MaxActionTextBytes {
				return fmt.Sprintf("guided_form field text exceeds %d bytes", MaxActionTextBytes)
			}
			switch field.Kind {
			case "", "text":
			case "toggle":
			case "select":
				if len(field.Options) < 2 || len(field.Options) > 12 {
					return "guided_form select requires 2 to 12 options"
				}
				seenOpts := make(map[string]bool, len(field.Options))
				for _, opt := range field.Options {
					if strings.TrimSpace(opt) == "" {
						return "guided_form select option cannot be empty"
					}
					if seenOpts[opt] {
						return fmt.Sprintf("duplicate guided_form select option %q", opt)
					}
					seenOpts[opt] = true
				}
			case "number":
				if field.Min != nil && field.Max != nil && *field.Min >= *field.Max {
					return "guided_form number requires min < max"
				}
				if field.Step != nil && *field.Step <= 0 {
					return "guided_form number requires a positive step"
				}
			default:
				return fmt.Sprintf("unsupported guided_form field kind %q", field.Kind)
			}
		}
	case "map":
		if len(c.Values) == 0 || len(c.Values) > MaxMapMarkers {
			return fmt.Sprintf("map requires 1 to %d markers", MaxMapMarkers)
		}
		for _, raw := range c.Values {
			var marker struct {
				Label string   `json:"label"`
				Title string   `json:"title"`
				Lat   *float64 `json:"lat"`
				Lng   *float64 `json:"lng"`
				Lon   *float64 `json:"lon"`
			}
			if err := json.Unmarshal(raw, &marker); err != nil {
				return "map markers must be objects"
			}
			if strings.TrimSpace(marker.Label) == "" && strings.TrimSpace(marker.Title) == "" {
				return "map marker missing label"
			}
			lng := marker.Lng
			if lng == nil {
				lng = marker.Lon
			}
			if marker.Lat == nil || lng == nil {
				return "map marker missing coordinates"
			}
			if math.IsNaN(*marker.Lat) || math.IsInf(*marker.Lat, 0) || *marker.Lat < -90 || *marker.Lat > 90 {
				return "map latitude out of range (-90..90)"
			}
			if math.IsNaN(*lng) || math.IsInf(*lng, 0) || *lng < -180 || *lng > 180 {
				return "map longitude out of range (-180..180)"
			}
		}
	case "quote_check":
		if len(c.Values) == 0 || len(c.Values) > MaxQuoteCheckItems {
			return fmt.Sprintf("quote_check requires 1 to %d claims", MaxQuoteCheckItems)
		}
		for _, raw := range c.Values {
			var item struct {
				Claim  string `json:"claim"`
				Status string `json:"status"`
				Source string `json:"source"`
				URL    string `json:"url"`
			}
			if err := json.Unmarshal(raw, &item); err != nil {
				return "quote_check items must be objects"
			}
			if strings.TrimSpace(item.Claim) == "" {
				return "quote_check item missing claim"
			}
			if len(item.Claim) > MaxCalloutBytes {
				return fmt.Sprintf("quote_check claim exceeds %d bytes", MaxCalloutBytes)
			}
			if item.Status != "" && item.Status != "verified" && item.Status != "needs_check" {
				return "quote_check status must be verified or needs_check"
			}
			if strings.TrimSpace(item.Source) == "" && strings.TrimSpace(item.URL) == "" {
				return "quote_check item missing source or url"
			}
			if strings.TrimSpace(item.URL) != "" {
				u, err := url.Parse(strings.TrimSpace(item.URL))
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					return "quote_check url must be a valid http(s) URL"
				}
			}
		}
	}
	return ""
}

func checkQuotas(c *Component) string {
	switch c.Type {
	case "table":
		if len(c.Values) > MaxTableRows || c.Rows > MaxTableRows {
			return fmt.Sprintf("table rows exceed %d", MaxTableRows)
		}
	case "chart":
		series := c.Series
		if series < 1 {
			series = 1
		}
		points := len(c.Values)
		if (points+series-1)/series > MaxChartPointsPerSeries {
			return fmt.Sprintf("chart points per series exceed %d", MaxChartPointsPerSeries)
		}
	}
	if c.Rows > 0 && c.Columns > 0 && c.Rows > MaxGridCells/c.Columns {
		return fmt.Sprintf("grid cells exceed %d", MaxGridCells)
	}
	return ""
}

func stateKey(bind string) (string, bool) {
	m := bindPattern.FindStringSubmatch(bind)
	if m == nil {
		return "", false
	}
	return strings.TrimPrefix(bind, "state."), true
}

func dataKey(ref string) (string, bool) {
	m := dataPattern.FindStringSubmatch(ref)
	if m == nil {
		return "", false
	}
	return strings.TrimPrefix(ref, "data."), true
}

func shortJSONError(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ":"); i >= 0 {
		msg = msg[i+1:]
	}
	msg = strings.TrimSpace(msg)
	if len(msg) > 60 {
		msg = msg[:60] + "…"
	}
	return msg
}

// ValidatePatch checks a small, typed state patch against the declared state
// keys. Patches may not introduce keys or change their JSON type.
func ValidatePatch(raw json.RawMessage, spec Spec) error {
	if len(raw) > MaxPatchBytes {
		return fmt.Errorf("UI state patch exceeds %d KB (max %d bytes)", MaxPatchBytes>>10, MaxPatchBytes)
	}
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(raw, &patch); err != nil {
		return fmt.Errorf("invalid UI state patch: %w", err)
	}
	for key, value := range patch {
		current, ok := spec.State[key]
		if !ok {
			return fmt.Errorf("UI state patch key %q is not declared", key)
		}
		if jsonKind(value) != jsonKind(current) {
			return fmt.Errorf("UI state patch key %q changes its type", key)
		}
	}
	return nil
}

func jsonKind(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "empty"
	}
	switch trimmed[0] {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "boolean"
	case 'n':
		return "null"
	default:
		return "number"
	}
}

// FallbackText keeps the agent's textual answer visible when a UI block cannot
// be rendered. The reason is short and safe for display in the chat window.
func FallbackText(title, reason string) string {
	if title == "" {
		return "UI block unavailable: " + reason
	}
	return title + " — UI block unavailable: " + reason
}

// WithProvenance attaches host-verified query_table provenance onto a valid spec JSON
// payload without perturbing the rest of its fields, overwriting any model-supplied key.
func WithProvenance(raw json.RawMessage, prov Provenance) json.RawMessage {
	if prov.SQL == "" && prov.Source == "" {
		return raw
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return raw
	}
	doc["provenance"] = prov
	out, err := json.Marshal(doc)
	if err != nil {
		return raw
	}
	return out
}

// EnforceQuoteCheckSources downgrades any `quote_check` claim whose external
// URL was not observed in `allowedURLs` so hallucinated URLs cannot stay verified.
func EnforceQuoteCheckSources(raw json.RawMessage, allowedURLs map[string]bool) json.RawMessage {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return raw
	}
	components, ok := doc["components"].([]any)
	if !ok {
		return raw
	}
	changed := false
	for _, rawComp := range components {
		comp, ok := rawComp.(map[string]any)
		if !ok || comp["type"] != "quote_check" {
			continue
		}
		values, ok := comp["values"].([]any)
		if !ok {
			continue
		}
		for _, rawItem := range values {
			item, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			urlStr, _ := item["url"].(string)
			urlStr = strings.TrimSpace(urlStr)
			if urlStr != "" && !allowedURLs[urlStr] && item["status"] == "verified" {
				item["status"] = "needs_check"
				changed = true
			}
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return raw
	}
	return out
}
