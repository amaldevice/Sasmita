import { bind } from 'mygo-runtime';

export interface WebSearchProvider {
  id: string;
  position: number;
  enabled: boolean;
  secretRef: string;
  apiKeyEnv: string;
  baseUrl: string;
  hasKey: boolean;
  detectedEnv: boolean;
  keyless: boolean;
  egress: 'local' | 'remote';
}

export interface ConnectionResult {
  ok: boolean;
  message: string;
}

export interface UpdateWebSearchRequest {
  enabled?: boolean;
  position?: number;
  baseUrl?: string;
  apiKey?: string;
}

export interface WebSearchIPC {
  listProviders(): Promise<WebSearchProvider[]>;
  updateProvider(id: string, req: UpdateWebSearchRequest): Promise<WebSearchProvider>;
  setEnabled(enabled: boolean): Promise<void>;
  test(id: string): Promise<ConnectionResult>;
}

const bindings = {
  listProviders: bind<[], WebSearchProvider[]>('shellService.ListWebSearchProviders', () => []),
  updateProvider: bind<[string, UpdateWebSearchRequest], WebSearchProvider>(
    'shellService.UpdateWebSearchProvider',
    (id, req) => [id, req],
  ),
  setEnabled: bind<[boolean], void>('shellService.SetWebSearchEnabled', (enabled) => [enabled]),
  test: bind<[string], ConnectionResult>('shellService.TestWebSearchProvider', (id) => [id]),
};

class MyGoWebSearchIPC implements WebSearchIPC {
  listProviders() { return bindings.listProviders(); }
  updateProvider(id: string, req: UpdateWebSearchRequest) { return bindings.updateProvider(id, req); }
  setEnabled(enabled: boolean) { return bindings.setEnabled(enabled); }
  test(id: string) { return bindings.test(id); }
}

const fixture: WebSearchProvider[] = [
  { id: 'tinysearch', position: 0, enabled: true, secretRef: 'sasmita-websearch-tinysearch', apiKeyEnv: 'TINYFISH_API_KEY', baseUrl: '', hasKey: true, detectedEnv: false, keyless: false, egress: 'remote' },
  { id: 'tavily', position: 1, enabled: true, secretRef: 'sasmita-websearch-tavily', apiKeyEnv: 'TAVILY_API_KEY', baseUrl: '', hasKey: false, detectedEnv: true, keyless: false, egress: 'remote' },
  { id: 'exa', position: 2, enabled: false, secretRef: 'sasmita-websearch-exa', apiKeyEnv: 'EXA_API_KEY', baseUrl: '', hasKey: false, detectedEnv: false, keyless: false, egress: 'remote' },
  { id: 'parallel', position: 3, enabled: true, secretRef: 'sasmita-websearch-parallel', apiKeyEnv: 'PARALLEL_API_KEY', baseUrl: '', hasKey: true, detectedEnv: false, keyless: false, egress: 'remote' },
  { id: 'firecrawl', position: 4, enabled: false, secretRef: 'sasmita-websearch-firecrawl', apiKeyEnv: 'FIRECRAWL_API_KEY', baseUrl: '', hasKey: false, detectedEnv: false, keyless: false, egress: 'remote' },
  { id: 'searxng', position: 5, enabled: true, secretRef: '', apiKeyEnv: '', baseUrl: 'http://127.0.0.1:8888', hasKey: false, detectedEnv: false, keyless: true, egress: 'local' },
  { id: 'exa-mcp', position: 6, enabled: false, secretRef: '', apiKeyEnv: '', baseUrl: '', hasKey: false, detectedEnv: false, keyless: true, egress: 'remote' },
];

class FakeWebSearchIPC implements WebSearchIPC {
  private rows = structuredClone(fixture);
  async listProviders() { return structuredClone(this.rows); }
  async updateProvider(id: string, req: UpdateWebSearchRequest) {
    const row = this.rows.find((item) => item.id === id)!;
    if (req.enabled !== undefined) row.enabled = req.enabled;
    if (req.position !== undefined) row.position = req.position;
    if (req.baseUrl !== undefined) row.baseUrl = req.baseUrl;
    if (req.apiKey) row.hasKey = true;
    return structuredClone(row);
  }
  async setEnabled(enabled: boolean) { this.rows.forEach((row) => (row.enabled = enabled)); }
  async test(_id: string) { return { ok: true, message: 'Connected · 312 ms' }; }
}

export function createWebSearchIPC(): WebSearchIPC {
  if (new URLSearchParams(location.search).get('fake') === '1') return new FakeWebSearchIPC();
  return new MyGoWebSearchIPC();
}
