# Design

Source: the brand identity board and prototype variant D on branch `prototype/brand-redesign` (`npm run proto` there), approved in review and built into `frontend/src`. Reference quality bar: ChatGPT, Claude, Gemini and Grok desktop (icons, background, motion), kept lean.

## World

**Aubergine night, cream ink, violet and gold.** A familiar chat workspace (labelled sidebar, thread, composer at the bottom, canvas beside the thread) whose identity comes from the brand board: the gold-to-violet S mark, a display serif for headings, a coloured sidebar, and light that answers the pointer on the home screen. Sasmita's own signal is the four-point star from the logo.

## Theme

- Default **dark**. Light is available with the same token names. Every neutral is tinted from the brand violet: one grey family.
- Colour has jobs, not decoration.

| Token | Dark | Light | Job |
|---|---|---|---|
| `--ground` / `--bg` | #0E0A14 | #F8F3EC | Main area, thread |
| `--side-ground` | #1D1233 → #140D23 | #EFE7F1 → #EBE2EE | Sidebar and rail (gradient) |
| `--side` | #130F1B | #F1EAE2 | Canvas panel |
| `--surface` | #1A1524 | #FFFDFA | Composer, cards, menus |
| `--raise` | #251E31 | #EEE6EA | Hover, selected segment, user bubble |
| `--line` / `--line-strong` | #2C243A / #3B3149 | #E5DCDC / #D6CAD0 | 1px borders |
| `--text` | #F4ECE1 | #1C1426 | Body text; primary buttons use it as fill (`--ink-btn`) |
| `--mute` / `--faint` | #A99EB6 / #8E849C | #665C72 / #736980 | Secondary text, hints |
| `--accent` / `--flow` | #B39BFF | #6A3FD9 | Data, visuals, active controls. Never the primary button |
| `--violet` | #8B5CF6 | #7C4DEA | Chart series, switch on, brand lines |
| `--attn` / `--gold` | #F6C177 | #8F5A0E / #D9963A | What waits for the user (approval, pending badge), the star |
| `--ok` | #7BD8A4 | #1F7A4B | Done, artifact running, finished elsewhere |
| `--danger` | #FF8F8F | #B42318 | Errors only |

## Type

- **Display:** Gilda Display (SIL OFL 1.1, self-hosted in `frontend/public/fonts`), regular weight only. Used for the wordmark, empty-state heading (44px), answer titles (30px Chat, 42px Baca), and view titles (34px). Hierarchy in serif comes from size, never weight.
- **UI and body:** system sans (SF Pro). Body 16px/1.7 in answers, 15px elsewhere, measure ~68ch.
- **Mono** (SF Mono) only for data and measurements: usage line, tool names, numbers in tables, model context sizes.
- No eyebrow labels and no uppercase section labels; section labels are sentence case ("Terbaru").

## Shape and layout

- Radius scale: controls 8–10px, cards and menus 14px, composer 24px, pills (chips, user bubble 18px) fully round. Icon buttons 34px.
- No floating panels: the sidebar sits flush left, the thread fills the rest, the canvas joins as a third column.
- Sidebar 272px; collapses to a 64px rail with the button in its header or ⌘\. Icons sit in a fixed 48px column so only labels fade. In the rail the mark is the expand button. Baca uses the rail automatically.
- Reading column 720px (Chat) and 1040px (Baca); the composer docks to the same width.
- Header: title and Mode on the left; Chat/Baca switch, answer format (three icon buttons), provider, theme, language, and one ⋯ menu (rename, move, open folder, export, delete) on the right.
- Canvas: opening an artifact beside the chat tucks the sidebar into the rail and restores it on close. Full screen covers everything right of the rail; Esc steps back.
- Answer formats: **1 column** (Chat default), **2 below** (Baca default), **side by side**.

## Key components

- **Composer:** card with the textarea on top and a bar below: outlined paperclip button, Mode and Model chips (pills with a chevron), round Send button that fills with ink when there is text. Enter sends, Shift+Enter adds a line. Attachments show as file chips with a remove button.
- **User message:** right-aligned bubble on `--raise`. **Answer:** no card; serif title, body text, usage on hover.
- **Activity:** one line with the star ("Bekerja 5 dtk ›"); the star twinkles while working; opens into a timeline with mono tool chips and green or dashed markers.
- **Visual skeleton:** star plus "Menyiapkan visual…", then shimmer blocks shaped like the coming visual.
- **Empty state:** mark plus serif heading, one sentence, four suggestion cards in a 2×2 grid, each with an icon from its visual hint.
- **Approval:** inline card with a gold border and gold wash that breathes until handled; shield icon, action, tool, resource and impact in plain language; buttons "Izinkan sekali" (ink), "Selalu izinkan di proyek ini" (outlined), "Tolak" (ghost). Sidebar badge: gold when a run waits, green when work finished elsewhere.
- **Recent row:** the conversation row opens the chat; a ⋯ button at its end opens an in-flow menu under the row (rename in place, move dialog, export, delete in danger colour). The open conversation's header ⋯ menu carries the same actions.
- **Settings:** serif title, rows with a label and one control: segmented choices, a switch, or a button that names its action ("Ringkas sekarang", "Kelola").

## Motion

- **Signature:** on the home screen a violet bloom trails the pointer, a gold light follows closer, a dot field lights up under it, and two brand lines (a violet arc and a gold horizon) brighten where the light passes. A sheen runs along the lines once on open. CSS and SVG only, no WebGL (the one WebGL slot belongs to artifacts); the rAF loop stops once the light settles. Home only: text being read never moves for style.
- **While working:** a violet-to-gold edge of light travels the composer rim; Send becomes Stop.
- **Feedback:** 120–360ms; blocks rise in; menus pop from their trigger; press scales to 0.94–0.97. Three easing tokens, one job each:
  - `--ease-out: cubic-bezier(0.23, 1, 0.32, 1)` — the default: entrances, press feedback, hovers and popovers (fast start, long gentle settle).
  - `--ease-in-out: cubic-bezier(0.65, 0, 0.35, 1)` — symmetric travel between two resting states: switch knobs and the approval ring's breathing pulse.
  - `--ease-drawer: cubic-bezier(0.32, 0.72, 0, 1)` — large surfaces sliding in space: the sidebar rail and the artifact panel.
- `prefers-reduced-motion`: every animation and transition jumps to its end state, and the pointer light stays still.

## Avoid

Big number with small label rows, colour-swatch legends, a single accented word, gradient text, decorative glass, emoji or glyphs as icons, mono as a "technical" costume, uppercase eyebrow labels, cards nested in cards, a second accent hue outside violet and gold.

## Language

UI in Indonesian and English. Numbers follow the locale (0,11 / 0.11). Copy must survive longer English or Indonesian strings.
