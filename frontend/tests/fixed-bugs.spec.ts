import { expect, test } from '@playwright/test';
import { egressProviderLabel, isLoopbackBaseURL } from '../src/lib/egress';
import { sourcesFromOutput } from '../src/lib/websearch';

function mulberry32(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a |= 0;
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** Bug fix 848e0f2: loopback base URLs always yield empty egress label; remote URLs surface displayName or kind. */
test('property: egressProviderLabel treats loopback URLs as local and remote URLs as remote', () => {
  const rand = mulberry32(0x848e0f2);
  const loopbackHosts = ['127.0.0.1', 'localhost', '[::1]'];
  const remoteHosts = ['api.openai.com', 'openrouter.ai', '10.0.0.8', '192.168.1.50'];
  const schemes = ['http', 'https'];
  const names = ['', '   ', 'OpenAI Primary', 'Custom Remote'];

  expect(egressProviderLabel(undefined)).toBe('');

  for (let i = 0; i < 60; i++) {
    const scheme = schemes[Math.floor(rand() * schemes.length)];
    const port = 1000 + Math.floor(rand() * 50000);
    const localHost = loopbackHosts[Math.floor(rand() * loopbackHosts.length)];
    const remoteHost = remoteHosts[Math.floor(rand() * remoteHosts.length)];
    const displayName = names[Math.floor(rand() * names.length)];
    const kind = rand() < 0.5 ? 'openai-compatible' : 'anthropic-compatible';

    const localUrl = `${scheme}://${localHost}:${port}/v1`;
    expect(isLoopbackBaseURL(localUrl)).toBe(true);
    expect(
      egressProviderLabel({
        id: 'p-local',
        kind,
        displayName,
        baseUrl: localUrl,
        auth: '',
        headers: null,
        acpAdapter: '',
        acpCommand: '',
        acpModel: '',
        createdAt: '2026-11-30T00:00:00Z',
        updatedAt: '2026-11-30T00:00:00Z',
      }),
    ).toBe('');

    const remoteUrl = `${scheme}://${remoteHost}:${port}/v1`;
    expect(isLoopbackBaseURL(remoteUrl)).toBe(false);
    expect(
      egressProviderLabel({
        id: 'p-remote',
        kind,
        displayName,
        baseUrl: remoteUrl,
        auth: 'bearer',
        headers: null,
        acpAdapter: '',
        acpCommand: '',
        acpModel: '',
        createdAt: '2026-11-30T00:00:00Z',
        updatedAt: '2026-11-30T00:00:00Z',
      }),
    ).toBe(displayName.trim() || kind);
  }
});

/** Bug fix c901d87: sourcesFromOutput handles non-strings, error payloads, and valid result lists consistently. */
test('property: sourcesFromOutput preserves indexed results and flags unavailable payloads', () => {
  const rand = mulberry32(0xc901d87);

  for (const nonStr of [null, undefined, 42, { results: [] }]) {
    expect(sourcesFromOutput(nonStr)).toEqual({ sources: [], unavailable: false });
  }
  expect(sourcesFromOutput('{not-json')).toEqual({ sources: [], unavailable: true });
  expect(sourcesFromOutput(JSON.stringify({ error: 'rate limited' }))).toEqual({
    sources: [],
    unavailable: true,
  });

  for (let trial = 0; trial < 40; trial++) {
    const count = Math.floor(rand() * 6);
    const results = Array.from({ length: count }, (_, idx) => ({
      title: `Result ${trial}-${idx}`,
      url: `https://example-${idx}.org/item-${trial}`,
      snippet: `Snippet ${idx}`,
      domain: `example-${idx}.org`,
      date: '2026-11-30',
    }));
    const parsed = sourcesFromOutput(JSON.stringify({ query: 'test', results }));
    expect(parsed.unavailable).toBe(count === 0);
    expect(parsed.sources).toHaveLength(count);
    parsed.sources.forEach((src, i) => {
      expect(src.n).toBe(i + 1);
      expect(src.url).toBe(results[i].url);
    });
  }
});

/** Bug fix 39857a4: websearch approval hides project-scoped Allow always when projectId is absent, and shows allow-conversation. */
test('property: websearch approval card hides project grant without projectId and shows it with projectId', async ({
  page,
}) => {
  for (const projectId of ['', 'proj-1']) {
    await page.addInitScript((pid) => {
      const now = new Date().toISOString();
      const convId = 'conv-ws-grant';
      const runId = 'run-ws-grant';
      const approval = {
        approvalId: 'appr-ws-1',
        runId,
        callId: 'call-ws-1',
        toolId: 'websearch',
        projectId: pid,
        status: 'pending',
        action: 'Cari di web',
        resource: 'duckduckgo',
        impact: 'Mengirim query ke penyedia web search',
        message: 'Izinkan pencarian web?',
        arguments: '{"query":"sasmita"}',
        argsHash: 'ah-1',
        policyHash: 'ph-1',
      };
      localStorage.setItem(
        'sasmita.fake.v1',
        JSON.stringify({
          conversations: [
            {
              id: convId,
              projectId: pid,
              title: 'Web search test',
              activeModeId: 'chat',
              createdAt: now,
              updatedAt: now,
            },
          ],
          details: {
            [convId]: {
              conversation: {
                id: convId,
                projectId: pid,
                title: 'Web search test',
                activeModeId: 'chat',
                createdAt: now,
                updatedAt: now,
              },
              messages: [
                {
                  id: 'm1',
                  role: 'user',
                  content: [{ type: 'text', text: 'cari berita' }],
                  createdAt: now,
                },
              ],
            },
          },
          snapshots: {
            [runId]: {
              runId,
              status: 'awaiting_approval',
              answer: '',
              events: [{ kind: 'approval', runId, approval }],
            },
          },
          runs: [{ runId, conversationId: convId, status: 'awaiting_approval', answer: '' }],
          projects: pid
            ? [{ id: pid, name: 'Workspace', rootUri: '/tmp/ws', createdAt: now, updatedAt: now }]
            : [],
          approvals: {
            [approval.approvalId]: {
              runId,
              conversationId: convId,
              decision: null,
              card: approval,
            },
          },
        }),
      );
    }, projectId);

    await page.goto('/?fake=1');
    const card = page.getByTestId('approval-card');
    await expect(card).toBeVisible();
    await expect(page.getByTestId('approve-conversation')).toBeVisible();
    if (projectId === '') {
      await expect(page.getByTestId('approve-always')).toHaveCount(0);
    } else {
      await expect(page.getByTestId('approve-always')).toBeVisible();
    }
  }
});
