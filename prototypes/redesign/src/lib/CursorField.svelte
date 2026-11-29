<script lang="ts">
  // Home background that answers the pointer: a violet bloom trails slowly, a gold light follows
  // closer, and a dot field lights up under it. No WebGL (the one WebGL slot belongs to artifacts):
  // two transformed layers and one mask, and the rAF loop sleeps as soon as the light settles.
  function field(host: HTMLDivElement) {
    const bloom = host.querySelector<HTMLElement>('.bloom')!;
    const spark = host.querySelector<HTMLElement>('.spark')!;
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
      host.style.setProperty('--mx', `${s.x}px`);
      host.style.setProperty('--my', `${s.y}px`);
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
    const wake = () => { if (!raf) raf = requestAnimationFrame(tick); };

    const move = (e: PointerEvent) => {
      const r = host.getBoundingClientRect();
      target = { x: e.clientX - r.left, y: e.clientY - r.top };
      wake();
    };
    const leave = () => { target = rest(); wake(); };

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
</div>

<style>
  .field {
    --dot: rgb(244 236 225 / 0.2);
    position: absolute; inset: 0; z-index: -1; overflow: hidden; pointer-events: none;
    animation: fade-in 900ms var(--ease) both;
  }
  :global([data-theme='light']) .field { --dot: rgb(75 45 155 / 0.24); }
  .dots {
    position: absolute; inset: 0;
    background-image: radial-gradient(circle at 1px 1px, var(--dot) 1px, transparent 1.5px);
    background-size: 22px 22px;
    -webkit-mask-image: radial-gradient(240px circle at var(--mx, 50%) var(--my, 40%), #000, transparent);
    mask-image: radial-gradient(240px circle at var(--mx, 50%) var(--my, 40%), #000, transparent);
  }
  .bloom, .spark { position: absolute; left: 0; top: 0; border-radius: 50%; will-change: transform; }
  .bloom {
    width: 760px; height: 760px; margin: -380px 0 0 -380px;
    background: radial-gradient(closest-side, var(--glow-a), transparent);
  }
  .spark {
    width: 240px; height: 240px; margin: -120px 0 0 -120px;
    background: radial-gradient(closest-side, var(--glow-gold), transparent);
    opacity: 0.35;
  }
  @keyframes fade-in { from { opacity: 0; } }
</style>
