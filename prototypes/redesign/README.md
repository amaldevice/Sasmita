# PROTOTYPE: brand redesign (throwaway)

Question: what should the Sasmita chat workspace look like in the brand board's world
(aubergine night, cream ink, violet + gold, serif display)? Reference bar: ChatGPT, Claude,
Gemini, Grok (icons, background, motion), kept lean.

Run: `npm run proto`, then open http://127.0.0.1:5199/?variant=A

- `?variant=` `A` Kanvas (icon rail + thread + canvas panel), `B` Fokus (no sidebar, ⌘K, aurora home), `C` Klasik (ChatGPT/Claude standard).
- `?screen=` `home`, `thinking`, `answer`, `approval`, `settings`. `?theme=` `dark` or `light`.
- Hover the `PROTO` tab bottom-right to switch; `←` / `→` cycle variants.

Shared across variants: tokens (`src/tokens.css`), icon set, mark, answer content, approval card,
settings dialog. Each variant owns its shell, navigation, home and composer placement.

Motion: composer rim light while working (violet to gold), four-point star twinkles while thinking,
diagram draws itself once, answer blocks rise in sequence, approval breathes in gold until handled.
All CSS; `prefers-reduced-motion` jumps to the end state.

Serif: Gilda Display (SIL OFL 1.1, `public/fonts/OFL-GildaDisplay.txt`), closest open face to the
brand board wordmark. Content is sample data; nothing talks to the Go core.
