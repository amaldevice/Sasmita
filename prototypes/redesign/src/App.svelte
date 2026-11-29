<script lang="ts">
  // PROTOTYPE: three structurally different shells for the brand redesign, switchable via
  // ?variant=A|B|C (and ?screen=, ?theme=). Content and tokens are shared; layout is not.
  import Settings from './lib/Settings.svelte';
  import Switcher from './lib/Switcher.svelte';
  import { proto } from './lib/proto.svelte';
  import VariantA from './variants/VariantA.svelte';
  import VariantB from './variants/VariantB.svelte';
  import VariantC from './variants/VariantC.svelte';
  import VariantD from './variants/VariantD.svelte';
</script>

{#if proto.variant === 'B'}
  <VariantB />
{:else if proto.variant === 'C'}
  <VariantC />
{:else if proto.variant === 'D'}
  <VariantD />
{:else}
  <VariantA />
{/if}

{#if proto.screen === 'settings'}
  <Settings />
{/if}

{#if import.meta.env.DEV}
  <Switcher />
{/if}
