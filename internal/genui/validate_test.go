package genui

import (
	"encoding/json"
	"strings"
	"testing"
)

// validSpec is the smallest UI block that exercises every Tier 1 component and
// a view-local binding. It is the known-good literal the validator is tested
// against; the invalid cases below change exactly one property at a time.
func validSpec() json.RawMessage {
	return json.RawMessage(`{
		"schemaVersion":"sasmita.ui/v1",
		"blockId":"uib_rounding",
		"kind":"interactive",
		"title":"Rounding explorer",
		"summary":"Compare rounding modes.",
		"state":{"resolution":"cell","threshold":76,"showErrors":false},
		"data":{"source":{"source":"artifact://rows"}},
		"components":[
			{"id":"resolution","type":"tabs","label":"Resolution","bind":"state.resolution","options":["sample","cell"]},
			{"id":"threshold","type":"slider","label":"Threshold","bind":"state.threshold","min":0,"max":100,"step":1},
			{"id":"show-errors","type":"toggle","label":"Show errors","bind":"state.showErrors"},
			{"id":"series","type":"chart","label":"Error by threshold","values":[{"label":"0","value":1},{"label":"1","value":2}]},
			{"id":"rows","type":"table","label":"Samples","dataRef":"data.source"},
			{"id":"flow","type":"mermaid","label":"Flow","source":"A[Start] --> B[End]"},
			{"id":"metrics","type":"kpi","label":"Summary","values":[{"label":"Bias","value":"0.1"}]},
			{"id":"formula","type":"math","label":"Formula","source":"E = mc^2"}
		]
	}`)
}

func TestValidateAcceptsKnownGoodUIBlock(t *testing.T) {
	res := Validate(validSpec())
	if !res.OK {
		t.Fatalf("valid UI block rejected: %s", res.Reason)
	}
	if res.Spec.BlockID != "uib_rounding" || len(res.Spec.Components) != 8 {
		t.Fatalf("parsed spec = %+v", res.Spec)
	}
}

func TestValidateFailsClosedWithShortReason(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(string) string
		wantKey string
	}{
		{"unknown schema version", func(s string) string {
			return strings.Replace(s, "sasmita.ui/v1", "sasmita.ui/v2", 1)
		}, "schema version"},
		{"unknown component", func(s string) string {
			return strings.Replace(s, `"type":"chart"`, `"type":"iframe"`, 1)
		}, "component"},
		{"undeclared binding", func(s string) string {
			return strings.Replace(s, "state.threshold", "state.missing", 1)
		}, "bind"},
		{"undeclared data ref", func(s string) string {
			return strings.Replace(s, "data.source", "data.ghost", 1)
		}, "dataref"},
		{"duplicate component id", func(s string) string {
			return strings.Replace(s, `"id":"rows"`, `"id":"series"`, 1)
		}, "duplicate"},
		{"missing summary", func(s string) string {
			return strings.Replace(s, `"summary":"Compare rounding modes.",`, "", 1)
		}, "summary"},
		{"invalid slider range", func(s string) string {
			return strings.Replace(s, `"min":0,"max":100`, `"min":100,"max":0`, 1)
		}, "slider"},
		{"disallowed action", func(s string) string {
			return strings.Replace(s, `"components":[`, `"actions":[{"id":"x","type":"shell","handler":"rm"}],"components":[`, 1)
		}, "actions"},
		{"malformed json", func(string) string { return `{"schemaVersion":` }, "invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(json.RawMessage(tc.mutate(string(validSpec()))))
			if res.OK {
				t.Fatal("invalid UI block was accepted")
			}
			if res.Reason == "" {
				t.Fatal("fail-closed result has no reason")
			}
			if !strings.Contains(strings.ToLower(res.Reason), tc.wantKey) {
				t.Fatalf("reason %q does not mention %q", res.Reason, tc.wantKey)
			}
			if len(res.Reason) > 120 {
				t.Fatalf("reason is not short: %d bytes", len(res.Reason))
			}
		})
	}
}

func TestValidateEnforcesTADQuotas(t *testing.T) {
	// The quota checks are driven by independent literal specs, not by a
	// reimplementation of the validator's counting logic.
	cases := []struct {
		name string
		spec string
		want string
	}{
		{"component nodes", quotaSpec(101, 0, 0, 0, 0), "components"},
		{"interactive controls", quotaSpec(0, 21, 0, 0, 0), "controls"},
		{"inline table rows", quotaSpec(0, 0, 201, 0, 0), "rows"},
		{"chart points per series", quotaSpec(0, 0, 0, 5001, 0), "points"},
		{"grid cells", quotaSpec(0, 0, 0, 0, 4097), "cells"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(json.RawMessage(tc.spec))
			if res.OK || !strings.Contains(strings.ToLower(res.Reason), tc.want) {
				t.Fatalf("result = ok:%v reason:%q, want %q", res.OK, res.Reason, tc.want)
			}
		})
	}

	large := `{"schemaVersion":"sasmita.ui/v1","blockId":"uib_big","summary":"Big.","components":[{"id":"x","type":"math","source":"` +
		strings.Repeat("x", MaxSpecBytes+1) + `"}]}`
	if res := Validate(json.RawMessage(large)); res.OK || !strings.Contains(res.Reason, "payload") {
		t.Fatalf("oversized payload: ok:%v reason:%q", res.OK, res.Reason)
	}
}

// quotaSpec builds a literal spec with exactly the requested excess. controls,
// rows, points and cells are separate so each quota test isolates one rule.
func quotaSpec(components, controls, rows, points, cells int) string {
	parts := make([]string, 0, components+controls+3)
	for i := 0; i < components; i++ {
		parts = append(parts, `{"id":"c`+itoa(i)+`","type":"math","source":"x"}`)
	}
	states := make([]string, 0, controls+1)
	for i := 0; i < controls; i++ {
		parts = append(parts, `{"id":"k`+itoa(i)+`","type":"toggle","bind":"state.k`+itoa(i)+`"}`)
		states = append(states, `"k`+itoa(i)+`":false`)
	}
	if rows > 0 {
		values := make([]string, 0, rows)
		for i := 0; i < rows; i++ {
			values = append(values, `{"a":1}`)
		}
		parts = append(parts, `{"id":"table","type":"table","values":[`+strings.Join(values, ",")+`]}`)
	}
	if points > 0 {
		values := make([]string, 0, points)
		for i := 0; i < points; i++ {
			values = append(values, `{"label":"p","value":1}`)
		}
		parts = append(parts, `{"id":"chart","type":"chart","series":1,"values":[`+strings.Join(values, ",")+`]}`)
	}
	if cells > 0 {
		parts = append(parts, `{"id":"grid","type":"chart","rows":`+itoa(cells)+`,"columns":1}`)
	}
	return `{"schemaVersion":"sasmita.ui/v1","blockId":"uib_quota","summary":"Quota.",` +
		`"state":{` + strings.Join(states, ",") + `},"components":[` + strings.Join(parts, ",") + `]}`
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var out []byte
	for n > 0 {
		out = append([]byte{byte('0' + n%10)}, out...)
		n /= 10
	}
	return string(out)
}

func TestValidatePatchRejectsOversizedAndUnknownKeys(t *testing.T) {
	res := Validate(validSpec())
	if !res.OK {
		t.Fatal(res.Reason)
	}
	if err := ValidatePatch(json.RawMessage(`{"threshold":80}`), res.Spec); err != nil {
		t.Fatalf("valid patch rejected: %v", err)
	}
	if err := ValidatePatch(json.RawMessage(`{"ghost":1}`), res.Spec); err == nil {
		t.Fatal("unknown state key accepted")
	}
	big := json.RawMessage(`{"threshold":"` + strings.Repeat("x", MaxPatchBytes+1) + `"}`)
	if err := ValidatePatch(big, res.Spec); err == nil || !strings.Contains(err.Error(), "patch") {
		t.Fatalf("oversized patch: %v", err)
	}
}

func TestFallbackTextPreservesSummaryAndReason(t *testing.T) {
	text := FallbackText("Rounding explorer", "unknown component: iframe")
	if !strings.Contains(text, "Rounding explorer") || !strings.Contains(text, "unknown component: iframe") {
		t.Fatalf("fallback = %q", text)
	}
}

func TestValidateAcceptsNarrativeComponents(t *testing.T) {
	raw := json.RawMessage(`{
		"schemaVersion":"sasmita.ui/v1",
		"blockId":"uib_narrative",
		"kind":"static",
		"title":"Margin findings",
		"summary":"Gap warning, two source citations, and three follow-up steps.",
		"components":[
			{"id":"gap","type":"callout","tone":"warning","label":"Celah data","source":"Sheet Q4 omits Medan shipping subsidies."},
			{"id":"refs","type":"evidence_strip","label":"Sumber","values":[
				{"source":"penjualan_nusantara.xlsx","location":"Sheet Q4","excerpt":"Sumatera Q4 Rp 1,16 M"},
				{"source":"Laporan_Margin_2026.pdf","location":"Hal. 13","excerpt":"Tarif angkutan laut naik 24%"}
			]},
			{"id":"next","type":"timeline","label":"Langkah lanjut","values":[
				{"label":"Bandingkan ongkir Medan","status":"done","detail":"Q3 vs Q4"},
				{"label":"Siapkan ringkasan eksekutif","status":"current","detail":"1 halaman"},
				{"label":"Cek anomali stok","status":"pending","detail":"Kalimantan"}
			]}
		]
	}`)
	res := Validate(raw)
	if !res.OK {
		t.Fatalf("valid narrative UI block rejected: %s", res.Reason)
	}
	if len(res.Spec.Components) != 3 {
		t.Fatalf("components = %d, want 3", len(res.Spec.Components))
	}
}

func TestValidateNarrativeComponentsFailClosed(t *testing.T) {
	cases := []struct {
		name    string
		spec    string
		wantKey string
	}{
		{
			"callout empty source",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_c1","summary":"Gap.","components":[{"id":"c1","type":"callout","tone":"warning","source":"   "}]}`,
			"requires source",
		},
		{
			"callout invalid tone",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_c2","summary":"Gap.","components":[{"id":"c1","type":"callout","tone":"loud","source":"Missing data"}]}`,
			"tone",
		},
		{
			"callout oversized source",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_c3","summary":"Gap.","components":[{"id":"c1","type":"callout","source":"` + strings.Repeat("a", 2001) + `"}]}`,
			"exceeds",
		},
		{
			"evidence_strip empty values",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_e1","summary":"Evidence.","components":[{"id":"e1","type":"evidence_strip","values":[]}]}`,
			"at least one source",
		},
		{
			"evidence_strip missing source",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_e2","summary":"Evidence.","components":[{"id":"e1","type":"evidence_strip","values":[{"location":"Hal. 1"}]}]}`,
			"source",
		},
		{
			"evidence_strip exceeds quota",
			quotaNarrative("evidence_strip", 25),
			"exceed",
		},
		{
			"timeline empty values",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_t1","summary":"Steps.","components":[{"id":"t1","type":"timeline","values":[]}]}`,
			"at least one step",
		},
		{
			"timeline missing label",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_t2","summary":"Steps.","components":[{"id":"t1","type":"timeline","values":[{"detail":"No title"}]}]}`,
			"label",
		},
		{
			"timeline invalid status",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_t3","summary":"Steps.","components":[{"id":"t1","type":"timeline","values":[{"label":"Step 1","status":"bogus"}]}]}`,
			"status",
		},
		{
			"timeline exceeds quota",
			quotaNarrative("timeline", 25),
			"exceed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(json.RawMessage(tc.spec))
			if res.OK {
				t.Fatal("invalid narrative spec was accepted")
			}
			if res.Reason == "" || len(res.Reason) > 120 {
				t.Fatalf("unexpected fail reason: %q", res.Reason)
			}
			if !strings.Contains(strings.ToLower(res.Reason), tc.wantKey) {
				t.Fatalf("reason %q does not mention %q", res.Reason, tc.wantKey)
			}
		})
	}
}

func quotaNarrative(kind string, count int) string {
	items := make([]string, 0, count)
	for i := 0; i < count; i++ {
		if kind == "evidence_strip" {
			items = append(items, `{"source":"doc`+itoa(i)+`.pdf"}`)
		} else {
			items = append(items, `{"label":"Step `+itoa(i)+`"}`)
		}
	}
	return `{"schemaVersion":"sasmita.ui/v1","blockId":"uib_nq","summary":"Quota.","components":[{"id":"n1","type":"` + kind + `","values":[` + strings.Join(items, ",") + `]}]}`
}

func TestValidateAcceptsFollowUpsAndGuidedForm(t *testing.T) {
	raw := json.RawMessage(`{
		"schemaVersion":"sasmita.ui/v1",
		"blockId":"uib_actions",
		"kind":"interactive",
		"summary":"Preflight parameters and three follow-up actions.",
		"components":[
			{
				"id":"preflight",
				"type":"guided_form",
				"label":"Parameter analisis",
				"source":"Jalankan audit margin dengan parameter berikut:",
				"values":[
					{"id":"period","label":"Periode","kind":"select","options":["Q3","Q4","FY"],"default":"Q4"},
					{"id":"branch","label":"Cabang","kind":"text","placeholder":"Medan"},
					{"id":"cap","label":"Batas deviasi (%)","kind":"number","min":0,"max":100,"step":5,"default":15},
					{"id":"includeDraft","label":"Sertakan draft","kind":"toggle","default":true}
				]
			},
			{
				"id":"next-actions",
				"type":"follow_ups",
				"label":"Tindak lanjut",
				"values":[
					{"label":"Bandingkan ongkir Medan","prompt":"Bandingkan subsidi ongkir Medan Q3 vs Q4"},
					{"label":"Ringkas untuk direksi"},
					{"label":"Cek anomali Kalimantan","detail":"Periksa stok gudang"}
				]
			}
		]
	}`)
	res := Validate(raw)
	if !res.OK {
		t.Fatalf("valid action UI block rejected: %s", res.Reason)
	}
}

func TestValidateActionComponentsFailClosed(t *testing.T) {
	cases := []struct {
		name    string
		spec    string
		wantKey string
	}{
		{
			"follow_ups too few",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_f1","summary":"Act.","components":[{"id":"f","type":"follow_ups","values":[{"label":"Only one"}]}]}`,
			"follow_ups",
		},
		{
			"follow_ups too many",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_f2","summary":"Act.","components":[{"id":"f","type":"follow_ups","values":[{"label":"A"},{"label":"B"},{"label":"C"},{"label":"D"},{"label":"E"}]}]}`,
			"follow_ups",
		},
		{
			"follow_ups missing label",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_f3","summary":"Act.","components":[{"id":"f","type":"follow_ups","values":[{"label":"A"},{"prompt":"B"}]}]}`,
			"label",
		},
		{
			"follow_ups oversized text",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_f4","summary":"Act.","components":[{"id":"f","type":"follow_ups","values":[{"label":"A"},{"label":"B","prompt":"` + strings.Repeat("x", 501) + `"}]}]}`,
			"exceed",
		},
		{
			"follow_ups oversized detail",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_f5","summary":"Act.","components":[{"id":"f","type":"follow_ups","values":[{"label":"A"},{"label":"B","detail":"` + strings.Repeat("d", 501) + `"}]}]}`,
			"exceed",
		},
		{
			"guided_form duplicate select options",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_g0","summary":"Form.","components":[{"id":"g","type":"guided_form","values":[{"id":"a","label":"One","kind":"select","options":["Q4","Q4"]}]}]}`,
			"duplicate",
		},
		{
			"guided_form empty values",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_g1","summary":"Form.","components":[{"id":"g","type":"guided_form","values":[]}]}`,
			"guided_form",
		},
		{
			"guided_form duplicate field id",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_g2","summary":"Form.","components":[{"id":"g","type":"guided_form","values":[{"id":"a","label":"One"},{"id":"a","label":"Two"}]}]}`,
			"duplicate",
		},
		{
			"guided_form unknown field kind",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_g3","summary":"Form.","components":[{"id":"g","type":"guided_form","values":[{"id":"a","label":"One","kind":"script"}]}]}`,
			"kind",
		},
		{
			"guided_form select too few options",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_g4","summary":"Form.","components":[{"id":"g","type":"guided_form","values":[{"id":"a","label":"One","kind":"select","options":["only"]}]}]}`,
			"options",
		},
		{
			"guided_form number invalid range",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_g5","summary":"Form.","components":[{"id":"g","type":"guided_form","values":[{"id":"a","label":"One","kind":"number","min":10,"max":5}]}]}`,
			"min < max",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(json.RawMessage(tc.spec))
			if res.OK {
				t.Fatal("invalid action spec was accepted")
			}
			if res.Reason == "" || len(res.Reason) > 120 {
				t.Fatalf("unexpected reason: %q", res.Reason)
			}
			if !strings.Contains(strings.ToLower(res.Reason), tc.wantKey) {
				t.Fatalf("reason %q does not mention %q", res.Reason, tc.wantKey)
			}
		})
	}
}

func TestWithProvenanceAttachesMetadataWithoutMutatingValidSpec(t *testing.T) {
	raw := json.RawMessage(`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_sql","summary":"Sales.",` +
		`"provenance":{"source":"forged.csv","sql":"SELECT 1","rowCount":999},` +
		`"components":[{"id":"tbl","type":"table","values":[{"month":"Jan","total":120}]}]}`)
	zero := 0
	enriched := WithProvenance(raw, Provenance{
		Source:   "sales.csv",
		Sheet:    "sales",
		SQL:      "SELECT month, SUM(total) AS total FROM sales GROUP BY month ORDER BY month",
		RowCount: &zero,
	})
	res := Validate(enriched)
	if !res.OK {
		t.Fatalf("enriched spec rejected: %s", res.Reason)
	}
	if res.Spec.Provenance == nil || res.Spec.Provenance.RowCount == nil {
		t.Fatal("provenance or rowCount missing after Validate")
	}
	if res.Spec.Provenance.Source != "sales.csv" || res.Spec.Provenance.Sheet != "sales" ||
		*res.Spec.Provenance.RowCount != 0 || !strings.Contains(res.Spec.Provenance.SQL, "SELECT month") {
		t.Fatalf("unexpected provenance: %+v", res.Spec.Provenance)
	}
}

func TestValidateAcceptsMapAndQuoteCheck(t *testing.T) {
	raw := json.RawMessage(`{
		"schemaVersion":"sasmita.ui/v1",
		"blockId":"uib_map_qc",
		"summary":"Supply chain hubs and verified policy quotes.",
		"components":[
			{
				"id":"route-map",
				"type":"map",
				"label":"Rute distribusi",
				"values":[
					{"id":"jkt","label":"Jakarta Hub","lat":-6.2088,"lng":106.8456,"stepId":"s1"},
					{"id":"mdn","label":"Medan Hub","lat":3.5952,"lng":98.6722,"stepId":"s2"}
				]
			},
			{
				"id":"checks",
				"type":"quote_check",
				"label":"Verifikasi kutipan",
				"values":[
					{"claim":"Tarif laut naik 24%","status":"verified","source":"Laporan_Margin_2026.pdf","location":"Hal. 13","quote":"Tarif angkutan laut Desember naik 24%"},
					{"claim":"Standar SLA 48 jam","status":"needs_check","url":"https://example.com/sla","source":"Regulasi Logistik"}
				]
			}
		]
	}`)
	if res := Validate(raw); !res.OK {
		t.Fatalf("valid map/quote_check spec rejected: %s", res.Reason)
	}
}

func TestValidateMapAndQuoteCheckFailClosed(t *testing.T) {
	cases := []struct {
		name    string
		spec    string
		wantKey string
	}{
		{
			"map empty markers",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_m1","summary":"Map.","components":[{"id":"m","type":"map","values":[]}]}`,
			"marker",
		},
		{
			"map out of range latitude",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_m2","summary":"Map.","components":[{"id":"m","type":"map","values":[{"label":"Bad","lat":95.1,"lng":100}]}]}`,
			"latitude",
		},
		{
			"map out of range longitude",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_m3","summary":"Map.","components":[{"id":"m","type":"map","values":[{"label":"Bad","lat":0,"lng":-185}]}]}`,
			"longitude",
		},
		{
			"map missing coordinates",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_m4","summary":"Map.","components":[{"id":"m","type":"map","values":[{"label":"NoPos","lat":0}]}]}`,
			"coordinates",
		},
		{
			"quote_check missing source and url",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_q1","summary":"QC.","components":[{"id":"q","type":"quote_check","values":[{"claim":"Something","status":"verified"}]}]}`,
			"source",
		},
		{
			"quote_check rejects unsafe url",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_q2","summary":"QC.","components":[{"id":"q","type":"quote_check","values":[{"claim":"Bad link","status":"verified","url":"javascript:alert(1)"}]}]}`,
			"url",
		},
		{
			"quote_check invalid status",
			`{"schemaVersion":"sasmita.ui/v1","blockId":"uib_q3","summary":"QC.","components":[{"id":"q","type":"quote_check","values":[{"claim":"X","status":"invented","source":"doc.pdf"}]}]}`,
			"status",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(json.RawMessage(tc.spec))
			if res.OK {
				t.Fatal("invalid spec was accepted")
			}
			if res.Reason == "" || len(res.Reason) > 120 || !strings.Contains(strings.ToLower(res.Reason), tc.wantKey) {
				t.Fatalf("reason = %q, want keyword %q", res.Reason, tc.wantKey)
			}
		})
	}
}

func TestEnforceQuoteCheckSourcesDowngradesUnreturnedURL(t *testing.T) {
	raw := json.RawMessage(`{
		"schemaVersion":"sasmita.ui/v1","blockId":"uib_qchk","summary":"Quotes.",
		"components":[{"id":"q","type":"quote_check","values":[
			{"claim":"Real result","status":"verified","url":"https://real.example/doc","source":"Real"},
			{"claim":"Hallucinated","status":"verified","url":"https://fake.example/nope","source":"Fake"}
		]}]
	}`)
	allowed := map[string]bool{"https://real.example/doc": true}
	out := EnforceQuoteCheckSources(raw, allowed)
	res := Validate(out)
	if !res.OK {
		t.Fatal(res.Reason)
	}
	var items []struct {
		Claim  string `json:"claim"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(json.RawMessage(`[`+strings.Join(func() []string {
		s := make([]string, len(res.Spec.Components[0].Values))
		for i, v := range res.Spec.Components[0].Values {
			s[i] = string(v)
		}
		return s
	}(), ",")+`]`), &items)
	if items[0].Status != "verified" || items[1].Status != "needs_check" {
		t.Fatalf("items = %+v, want [verified, needs_check]", items)
	}
}
