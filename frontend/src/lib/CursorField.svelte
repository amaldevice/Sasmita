<script lang="ts">
  // Home background that answers the pointer: a violet bloom trails slowly, a gold light follows
  // closer, a dot field lights up under it, and the brand lines catch the light where it passes.
  // No WebGL (the one WebGL slot belongs to artifacts): transformed layers and masks only, and the
  // rAF loop sleeps as soon as the light settles.
  function field(host: HTMLDivElement) {
    const bloom = host.querySelector<HTMLElement>('.bloom')!;
    const spark = host.querySelector<HTMLElement>('.spark')!;
    const dots = host.querySelector<HTMLElement>('.dots')!;
    const shine = host.querySelector<HTMLElement>('.shine')!;
    const area = host.parentElement!;
    const still = matchMedia('(prefers-reduced-motion: reduce)').matches;

    const rest = () => ({ x: host.clientWidth * 0.5, y: host.clientHeight * 0.4 });
    let target = rest();
    const b = { ...target };
    const s = { ...target };
    let raf = 0;

    const paint = () => {
      bloom.style.transform = `translate3d(${b.x}px, ${b.y}px, 0)`;
      spark.style.transform = `translate3d(${s.x}px, ${s.y}px, 0)`;
      // Scope the pointer vars to the masked layers that consume them, so a
      // rAF tick does not invalidate inherited custom properties field-wide.
      for (const layer of [dots, shine]) {
        layer.style.setProperty('--mx', `${s.x}px`);
        layer.style.setProperty('--my', `${s.y}px`);
      }
    };
    const tick = () => {
      b.x += (target.x - b.x) * 0.08;
      b.y += (target.y - b.y) * 0.08;
      s.x += (target.x - s.x) * 0.16;
      s.y += (target.y - s.y) * 0.16;
      paint();
      const moving = Math.abs(target.x - b.x) + Math.abs(target.y - b.y) > 0.6;
      raf = moving ? requestAnimationFrame(tick) : 0;
    };
    const wake = () => {
      if (!raf) raf = requestAnimationFrame(tick);
    };

    const move = (e: PointerEvent) => {
      const r = host.getBoundingClientRect();
      target = { x: e.clientX - r.left, y: e.clientY - r.top };
      wake();
    };
    const leave = () => {
      target = rest();
      wake();
    };

    paint();
    if (still) return;
    area.addEventListener('pointermove', move);
    area.addEventListener('pointerleave', leave);
    return () => {
      cancelAnimationFrame(raf);
      area.removeEventListener('pointermove', move);
      area.removeEventListener('pointerleave', leave);
    };
  }
</script>

<div class="field" aria-hidden="true" {@attach field}>
  <div class="dots"></div>
  <div class="bloom"></div>
  <div class="spark"></div>
  <div class="horizon-glow"></div>
  {#each ['base', 'shine', 'sheen'] as layer (layer)}
    <svg class="lines {layer}" viewBox="0 0 1000 600" preserveAspectRatio="none">
      <path class="v" pathLength="1" d="M-40 720 Q380 380 1040 330" />
      <path class="g" pathLength="1" d="M-40 612 Q500 500 1040 612" />
    </svg>
  {/each}
</div>

<style>
  .field {
    position: absolute;
    inset: 0;
    z-index: -1;
    overflow: hidden;
    pointer-events: none;
    animation: fade-in 280ms var(--ease-out) both;
  }
  .dots {
    position: absolute;
    inset: 0;
    background-image: radial-gradient(circle at 1px 1px, var(--dot) 1px, transparent 1.5px);
    background-size: 22px 22px;
    -webkit-mask-image: radial-gradient(
      240px circle at var(--mx, 50%) var(--my, 40%),
      #000,
      transparent
    );
    mask-image: radial-gradient(240px circle at var(--mx, 50%) var(--my, 40%), #000, transparent);
  }
  .bloom,
  .spark {
    position: absolute;
    left: 0;
    top: 0;
    border-radius: 50%;
    will-change: transform;
  }
  .bloom {
    width: 760px;
    height: 760px;
    margin: -380px 0 0 -380px;
    background: radial-gradient(closest-side, var(--glow-a), transparent);
  }
  .spark {
    width: 240px;
    height: 240px;
    margin: -120px 0 0 -120px;
    background: radial-gradient(closest-side, var(--glow-gold), transparent);
    opacity: 0.35;
  }

  /* Brand lines (A's arc, B's horizon). The base layer is always faint; the shine layer is the
     same lines brighter and thicker, revealed only around the light, so the lines catch it. */
  .lines {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    overflow: visible;
  }
  .lines path {
    fill: none;
    vector-effect: non-scaling-stroke;
    stroke-linecap: round;
  }
  .base .v {
    stroke: var(--violet);
    stroke-width: 1.2;
    opacity: 0.4;
    filter: drop-shadow(0 0 10px var(--glow-a));
  }
  .base .g {
    stroke: var(--gold);
    stroke-width: 1.2;
    opacity: 0.55;
    filter: drop-shadow(0 -2px 10px var(--glow-gold));
  }
  .shine {
    -webkit-mask-image: radial-gradient(
      220px circle at var(--mx, 50%) var(--my, 40%),
      #000,
      transparent
    );
    mask-image: radial-gradient(220px circle at var(--mx, 50%) var(--my, 40%), #000, transparent);
  }
  .shine path {
    stroke-width: 2;
  }
  .shine .v {
    stroke: color-mix(in oklab, var(--accent) 70%, white);
    filter: drop-shadow(0 0 6px var(--violet)) drop-shadow(0 0 18px var(--violet));
  }
  .shine .g {
    stroke: color-mix(in oklab, var(--gold) 60%, white);
    filter: drop-shadow(0 0 6px var(--gold)) drop-shadow(0 0 20px var(--gold));
  }
  /* A sheen runs along both lines once when home opens, then rests. */
  .sheen path {
    stroke-width: 2;
    stroke-dasharray: 0.14 1.3;
    stroke-dashoffset: 0.14;
    animation: sheen 2600ms 500ms var(--ease-out) both;
  }
  .sheen .v {
    stroke: color-mix(in oklab, var(--accent) 60%, white);
    filter: drop-shadow(0 0 8px var(--violet));
  }
  .sheen .g {
    stroke: color-mix(in oklab, var(--gold) 55%, white);
    filter: drop-shadow(0 0 8px var(--gold));
    animation-delay: 800ms;
  }
  @keyframes sheen {
    from {
      stroke-dashoffset: 0.14;
      opacity: 1;
    }
    90% {
      opacity: 1;
    }
    to {
      stroke-dashoffset: -1.16;
      opacity: 0;
    }
  }
  .horizon-glow {
    position: absolute;
    left: 50%;
    bottom: -30%;
    width: 120%;
    height: 50%;
    translate: -50% 0;
    background: radial-gradient(50% 50% at 50% 50%, var(--glow-a), transparent);
    opacity: 0.6;
  }
  @keyframes fade-in {
    from {
      opacity: 0;
    }
  }
</style>
