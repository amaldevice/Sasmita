<script lang="ts">
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import { policyAction, policyImpact } from './policyText';
  import type { Approval, ApprovalDecision } from './types';

  let {
    approval,
    onresolve,
  }: {
    approval: Approval;
    onresolve: (decision: ApprovalDecision) => void;
  } = $props();
</script>

<section
  class="approval"
  data-testid="approval-card"
  data-pulsing="true"
  aria-label={i18n.t('approvalNeeded')}
>
  <div class="head">
    <span class="signal" aria-hidden="true"><Icon name="shield" size={17} /></span>
    <strong data-testid="approval-action">{policyAction(approval.action, i18n.locale)}</strong>
  </div>
  <dl>
    <dt>{i18n.t('tool')}</dt>
    <dd class="num" data-testid="approval-tool">{approval.toolId}</dd>
    <dt>{i18n.t('resource')}</dt>
    <dd data-testid="approval-resource">{approval.resource}</dd>
    <dt>{i18n.t('impact')}</dt>
    <dd data-testid="approval-impact">{policyImpact(approval.impact, i18n.locale)}</dd>
  </dl>
  <div class="actions">
    {#if approval.toolId === 'websearch'}
      <button
        class="primary"
        data-testid="approve-conversation"
        onclick={() => onresolve('allow_conversation')}
      >
        <Icon name="check" size={15} />{i18n.t('allowConversation')}
      </button>
    {/if}
    <button class="primary" data-testid="approve-once" onclick={() => onresolve('allow_once')}>
      <Icon name="check" size={15} />{i18n.t('allowOnce')}
    </button>
    {#if (approval.toolId !== 'websearch' || approval.projectId) && !approval.toolId.startsWith('acp:')}
      <button class="secondary" data-testid="approve-always" onclick={() => onresolve('always')}>
        <Icon name="lock" size={15} />{i18n.t('allowAlways')}
      </button>
    {/if}
    <button class="ghost" data-testid="deny-approval" onclick={() => onresolve('deny')}>
      <Icon name="close" size={15} />{i18n.t('deny')}
    </button>
  </div>
</section>

<style>
  .approval {
    position: relative;
    max-width: 720px;
    margin: 0 0 22px;
    padding: 14px 16px;
    border: 1px solid color-mix(in oklab, var(--gold) 55%, var(--line));
    border-radius: var(--r-card);
    background: linear-gradient(var(--gold-wash), var(--gold-wash)), var(--surface);
    animation: rise 280ms var(--ease-out) both;
  }
  /* Waiting pulse: a ring on a pseudo-element, compositor properties only
     (no animated box-shadow repaint). */
  .approval::before {
    content: '';
    position: absolute;
    inset: -1px;
    border: 1px solid var(--gold);
    border-radius: inherit;
    opacity: 0.5;
    pointer-events: none;
    animation: approval-ring 2.4s 400ms var(--ease-in-out) infinite;
  }
  @keyframes approval-ring {
    0%,
    100% {
      transform: scale(1);
      opacity: 0.5;
    }
    50% {
      transform: scale(1.02);
      opacity: 0.12;
    }
  }
  .head {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 12px;
  }
  .signal {
    display: grid;
    color: var(--attn);
  }
  dl {
    display: grid;
    grid-template-columns: 84px 1fr;
    gap: 6px 14px;
    margin: 0;
    font-size: 14.5px;
  }
  dt {
    color: var(--mute);
  }
  dd {
    margin: 0;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 16px;
  }
  button {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    height: 36px;
    padding: 0 14px;
    border-radius: var(--r-control);
    color: var(--text);
    font-size: 14px;
    font-weight: 500;
    white-space: nowrap;
    transition: transform 150ms var(--ease-out);
  }
  button.primary {
    background: var(--ink-btn);
    color: var(--ink-btn-text);
  }
  button.secondary {
    border-color: var(--line-strong);
  }
  button.ghost {
    color: var(--mute);
  }
</style>
