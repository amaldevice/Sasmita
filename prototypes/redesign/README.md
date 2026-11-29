# PROTOTYPE: brand redesign (throwaway)

Question: what should the Sasmita chat workspace look like in the brand board's world
(aubergine night, cream ink, violet + gold, serif display)? Reference bar: ChatGPT, Claude,
Gemini, Grok (icons, background, motion), kept lean.

Run: `npm run proto`, then open http://127.0.0.1:5199/ (defaults to variant D)

- `?variant=` `A` Kanvas (icon rail + thread + canvas panel), `B` Fokus (no sidebar, ⌘K, aurora home), `C` Klasik (ChatGPT/Claude standard), `D` Gabungan (C's sidebar that collapses into A's rail with ⌘\, plus A's canvas).
- `?screen=` `home`, `thinking`, `answer`, `approval`, `settings`. `?theme=` `dark` or `light`.
- `?convo=` `nn` (diagram) or `sales` (chart + table). `?visual=canvas` makes D open visuals in the canvas by default (also in Pengaturan > Tampilkan visual).
- Hover the `PROTO` tab bottom-right to switch; `←` / `→` cycle variants.

Feedback round 1: user liked A's rail (collapsed state) and C (expanded), and wants A's canvas
option for artifacts, visuals and charts. D is that combination: visuals stay in the thread by
default with "Buka di kanvas" on hover; opening the canvas tucks the sidebar into the rail and
closing it restores the sidebar; the canvas has a full-screen mode (Esc exits).

Feedback round 2: nicer attach button (outlined circle with paperclip, opens "Unggah file" /
"Dari folder proyek", shows an attachment chip) in every variant; D's home gets a background that
follows the pointer (violet bloom trails, gold light follows, dot field lights up under it).
Three.js was rejected for this: PRODUCT.md allows one live WebGL context and reserves it for
artifacts, and the idle budget is 150 MB. This is two transformed layers plus one mask; the rAF
loop stops once the light settles, and reduced motion keeps it static. Home only: text being read
never moves for style.

Shared across variants: tokens (`src/tokens.css`), icon set, mark, answer content, approval card,
settings dialog. Each variant owns its shell, navigation, home and composer placement.

Motion: composer rim light while working (violet to gold), four-point star twinkles while thinking,
diagram draws itself once, answer blocks rise in sequence, approval breathes in gold until handled.
All CSS; `prefers-reduced-motion` jumps to the end state.

Serif: Gilda Display (SIL OFL 1.1, `public/fonts/OFL-GildaDisplay.txt`), closest open face to the
brand board wordmark. Content is sample data; nothing talks to the Go core.
