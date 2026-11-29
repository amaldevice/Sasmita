<script lang="ts">
  // The brand S, painted gold-to-violet through the mono mark as a mask.
  let { size = 22 }: { size?: number } = $props();
</script>

<span class="mark" style:width="{size * 0.573}px" style:height="{size}px" role="img" aria-label="Sasmita"></span>

<style>
  .mark {
    display: inline-block;
    flex: none;
    background: linear-gradient(170deg, #f8d9a4 0%, #e6b06a 42%, #b07be0 64%, #8b5cf6 100%);
    -webkit-mask: url('/sasmita-mark.png') center / contain no-repeat;
    mask: url('/sasmita-mark.png') center / contain no-repeat;
  }
</style>
