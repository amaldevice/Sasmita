import type { ProviderProfile } from './connections';

const loopbackHosts = new Set(['localhost', '127.0.0.1', '::1']);

/** A base URL on a loopback host keeps media on this Mac (TAD §15). */
export function isLoopbackBaseURL(baseUrl: string): boolean {
  try {
    // WHATWG URL brackets IPv6 hosts; Go's url.Hostname() does not.
    const host = new URL(baseUrl.trim()).hostname.toLowerCase().replace(/^\[|\]$/g, '');
    return loopbackHosts.has(host);
  } catch {
    return false;
  }
}

/** The provider named beside media for a remote profile; '' for a local one.
 *  ACP profiles are always local (subscription agent, no base URL). */
export function egressProviderLabel(profile: ProviderProfile | undefined): string {
  if (!profile || profile.kind === 'acp' || isLoopbackBaseURL(profile.baseUrl)) return '';
  return profile.displayName.trim() || profile.kind;
}
