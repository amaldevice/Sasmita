<script lang="ts">
  import QuoteCheck from '../../uiblocks/QuoteCheck.svelte';

  let {
    props,
  }: {
    props: {
      label?: string;
      items?: {
        claim: string;
        status: 'verified' | 'needs_check';
        source: string;
        location?: string;
        url?: string;
        quote?: string;
      }[];
    };
  } = $props();
</script>

<QuoteCheck label={props.label} items={props.items ?? []} />
