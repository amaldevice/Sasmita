<script lang="ts">
  import { tick } from 'svelte';
  import ConceptCard from './ConceptCard.svelte';
  import { i18n } from './i18n.svelte';
  import type { ReadingConcept } from './concepts';

  interface Props {
    concept: ReadingConcept;
    anchorEl: HTMLElement;
    onClose: () => void;
  }
  let { concept, anchorEl, onClose }: Props = $props();

  let dialogEl = $state<HTMLElement | null>(null);
  let topPx = $state(0);
  let leftPx = $state(0);

  function positionPopover(): void {
    const rect = anchorEl.getBoundingClientRect();
    const pad = 12;
    const width = Math.min(360, window.innerWidth - pad * 2);
    const estHeight = dialogEl?.offsetHeight || 260;
    const rawLeft = rect.left + rect.width / 2 - width / 2;
    leftPx = Math.max(pad, Math.min(rawLeft, window.innerWidth - width - pad));
    const below = rect.bottom + 8;
    const above = rect.top - estHeight - 8;
    topPx =
      below + estHeight + pad <= window.innerHeight || above < pad
        ? Math.min(below, Math.max(pad, window.innerHeight - estHeight - pad))
        : above;
  }

  $effect(() => {
    void concept.id;
    void anchorEl;
    let cancelled = false;
    positionPopover();

    function handleWindowKey(event: KeyboardEvent): void {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      event.stopImmediatePropagation();
      onClose();
    }

    function handleWindowPointerDown(event: PointerEvent): void {
      const target = event.target as Node | null;
      if (!dialogEl || !target) return;
      if (dialogEl.contains(target) || anchorEl.contains(target)) return;
      onClose();
    }

    window.addEventListener('keydown', handleWindowKey, true);
    window.addEventListener('pointerdown', handleWindowPointerDown, true);
    window.addEventListener('resize', positionPopover);

    void tick().then(() => {
      if (cancelled) return;
      positionPopover();
      dialogEl?.focus({ preventScroll: true });
    });

    return () => {
      cancelled = true;
      window.removeEventListener('keydown', handleWindowKey, true);
      window.removeEventListener('pointerdown', handleWindowPointerDown, true);
      window.removeEventListener('resize', positionPopover);
    };
  });
</script>

<div
  bind:this={dialogEl}
  class="reading-popover"
  data-testid="reading-popover"
  role="dialog"
  aria-label={`${i18n.t('conceptTermLabel')}: ${concept.term}`}
  tabindex="-1"
  style:top={`${topPx}px`}
  style:left={`${leftPx}px`}
>
  <ConceptCard {concept} {onClose} />
</div>

<style>
  .reading-popover {
    position: fixed;
    z-index: 35;
    width: min(360px, calc(100vw - 24px));
    max-height: min(460px, calc(100vh - 24px));
    overflow-y: auto;
    padding: 14px;
    border: 1px solid var(--line-strong);
    border-radius: 12px;
    background: var(--surface);
    box-shadow: var(--shadow);
    transition:
      opacity 140ms var(--ease-out),
      transform 140ms var(--ease-out);
  }
  @starting-style {
    .reading-popover {
      opacity: 0;
      transform: translateY(4px);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .reading-popover {
      transition: none;
    }
  }
</style>
