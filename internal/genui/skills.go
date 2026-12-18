package genui

// skillDocs are the only per-component documentation the agent loads. Keep them
// compact: render_ui stays generic and these are fetched only when relevant.
//
// Guidance vs parser (#209): these docs emit only the documented subset
// (mermaid: LR/TD/TB, [rect]/(rounded)/{diamond}/((circle)), --> with |label|).
// The frontend parser (frontend/src/lib/uiblocks/mermaid.ts) deliberately
// tolerates a graceful superset — RL/BT, stadium shapes, `-- text -->`,
// `-- |label| -->`, extra edges — so slightly-off model output still renders.
var skillDocs = map[string]string{
	"chart": `chart: put small series in "values" as objects {label, value, series?}; ` +
		`for large series use "dataRef" to a declared data key with an artifact:// source. ` +
		`Label every series directly on the plot; never use a colour-box legend. ` +
		`Max 5000 inline points per series. Include units in the label.`,
	"table": `table: small grids use "values" as an array of row objects; large grids use ` +
		`"dataRef" and the host's bounded fetch. Column headers are the labels. ` +
		`Max 200 inline rows; paginate or use an artifact beyond that. ` +
		`No colour-box legend; keep numbers in monospace.`,
	"mermaid": `mermaid: "source" holds Mermaid flowchart text, one edge per line, for example ` +
		`"graph LR\\nA[Start] --> B{Valid?}\\nB -->|Yes| C[End]". An optional first line may declare ` +
		`"graph" or "flowchart" with direction LR, TD or TB. Node shapes: [rect], (rounded), ` +
		`{diamond decision}, ((circle)). Chain edges with --> and add optional |label| edge labels; ` +
		`branches and back-edges are supported. Keep labels short plain text, one statement per line, ` +
		`no HTML or scripts; the host renders it as a themed SVG flowchart.`,
	"kpi": `kpi: "values" is an array of {label, value} metrics, or use "dataRef". ` +
		`Render label and value at the same typographic weight in one sentence-like row. ` +
		`Do not use a big number above a small label. State the unit with the value.`,
	"math": `math: "source" is the expression (for example E = mc^2) and "label" names it. ` +
		`Explain variables in the block summary. No eval, no script tags, no external fonts.`,
	"slider": `slider: requires "bind": "state.<key>" where the key is declared in "state", ` +
		`plus "min" < "max" and an optional positive "step". Changing it is view-local: ` +
		`update immediately in Svelte, then persist a debounced state patch. Never call the model.`,
	"tabs": `tabs: requires "bind" to a declared state key and 2-20 "options". ` +
		`Selecting an option is a view-local change; do not call the model. ` +
		`Use plain text labels, not pills or colour boxes.`,
	"toggle": `toggle: requires "bind" to a declared boolean state key. ` +
		`It flips a view-local flag with no model call; persist the committed value debounced. ` +
		`Do not silently turn a toggle into a tool action.`,
	"callout": `callout: highlights a data gap, conflict, or assumption inline. ` +
		`Requires non-empty "source" body text (max 2000 bytes), optional "label" heading, and ` +
		`optional "tone" ("info", "warning", "critical"). Never invent missing numbers; keep prose concise.`,
	"evidence_strip": `evidence_strip: compact clickable citation cards linking claims to sources. ` +
		`Requires "values" array (1-24 items) of {source, location?, excerpt?, artifactId?} objects. ` +
		`State file/report name in "source" and page or sheet in "location".`,
	"timeline": `timeline: ordered horizontal or vertical sequence of steps. ` +
		`Requires "values" array (1-24 items) of {label, detail?, status?, meta?} objects where ` +
		`"status" is "done", "current", or "pending". Keep labels short and sequential.`,
	"follow_ups": `follow_ups: 2 to 4 single-click next-turn action chips rendered after the answer. ` +
		`Requires "values" array of {label, prompt?, detail?} objects (max 500 bytes per text). ` +
		`Clicking a chip sends "prompt" (or "label") as the next user Turn through the normal send gate.`,
	"guided_form": `guided_form: compact inline preflight form before starting the next Turn. ` +
		`Requires "values" array (1-8 fields) of {id, label, kind?, options?, min?, max?, step?, placeholder?, default?} ` +
		`where "kind" is "select" (2-12 options), "text", "number", or "toggle". Optional "source" sets prompt prefix.`,
	"map": `map: Leaflet marker map without WebGL, synchronized with timeline steps. ` +
		`Requires "values" array (1-50 markers) of {label, lat, lng, id?, stepId?, detail?} where ` +
		`lat is -90..90 and lng is -180..180. External map tiles require explicit egress approval; offline vector renders by default.`,
	"quote_check": `quote_check: claim verification table for Riset Mode linked to evidence_strip and Search results. ` +
		`Requires "values" array (1-24 items) of {claim, status ("verified" | "needs_check"), source, location?, url?, quote?, evidenceIndex?}. ` +
		`Never fabricate URLs; unreturned websearch URLs are downgraded to needs_check.`,
}
