<script lang="ts">
  import Spark from './Spark.svelte';
  // Skeleton matches the final answer's shape: activity line, visual, heading, text.
</script>

<div class="thinking" aria-live="polite">
  <div class="status"><Spark size={15} live /><span>Berpikir</span></div>
  <div class="sk vis"></div>
  <div class="sk h"></div>
  <div class="sk l" style:width="92%"></div>
  <div class="sk l" style:width="78%"></div>
  <div class="sk l" style:width="84%"></div>
</div>

<style>
  .thinking { display: flex; flex-direction: column; gap: 12px; animation: rise 300ms var(--ease) both; }
  .status { display: flex; align-items: center; gap: 9px; color: var(--mute); font-size: 14px; height: 30px; }
  .status span { animation: soft 1.6s ease-in-out infinite; }
  .sk {
    border-radius: 8px;
    background: linear-gradient(90deg, var(--surface) 0%, var(--raise) 50%, var(--surface) 100%) 0 0 / 200% 100%;
    animation: shimmer 1.6s linear infinite;
  }
  .vis { height: 132px; border-radius: var(--r-card); }
  .h { height: 26px; width: 46%; margin-top: 10px; }
  .l { height: 13px; }
  @keyframes soft { 50% { opacity: 0.55; } }
</style>
