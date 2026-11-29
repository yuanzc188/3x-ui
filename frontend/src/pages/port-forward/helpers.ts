import type { InboundOption } from '@/schemas/client';
import { formatInboundLabel } from '@/lib/inbounds/label';
import type { ForwardGroup, ForwardRule } from './types';

export function groupForwardRules(rules: ForwardRule[]): ForwardGroup[] {
  const groups = new Map<string | number, ForwardGroup>();
  for (const rule of rules) {
    const key = rule.groupKey || rule.id;
    const group = groups.get(key);
    if (group) group.bindings.push(rule);
    else groups.set(key, { ...rule, bindings: [rule] });
  }
  return [...groups.values()];
}

export function forwardInboundLabel(inbound: InboundOption, server: string): string {
  const name = formatInboundLabel(inbound.tag, inbound.remark);
  return [name, inbound.port, server].filter(Boolean).join(' · ');
}

export function inboundAlreadyBound(
  rules: ForwardRule[],
  inbound: InboundOption,
  editing: ForwardRule | null,
): boolean {
  return rules.some((r) => {
    if (r.id === editing?.id || (editing?.groupKey && r.groupKey === editing.groupKey))
      return false;
    return r.inboundId ? r.inboundId === inbound.id : r.inboundTag === inbound.tag;
  });
}

export type WhitelistMode = 'off' | 'global' | 'custom';

// whitelistMode mirrors the server's three-state resolution (effectiveDomains).
export function whitelistMode(r: Pick<ForwardRule, 'domainLimit' | 'domains'>): WhitelistMode {
  if (!r.domainLimit) return 'off';
  return (r.domains ?? '').trim() ? 'custom' : 'global';
}

// parsePastedPort reads a pasted port (whitespace and full-width digits tolerated);
// null means "not a port", and the paste is left to the browser.
export function parsePastedPort(text: string): number | null {
  const s = text.normalize('NFKC').trim();
  if (!/^\d{1,5}$/.test(s)) return null;
  const n = Number(s);
  return n >= 1 && n <= 65535 ? n : null;
}

export function parsePastedProxy(text: string) {
  const value = text.trimStart().replace(/(?:\r?\n)+$/, '');
  // IPv6 needs brackets to distinguish its colons from the field separators.
  const parts = /^(\[[\da-f:.]+\]|[^\s:/：]+)\s*[:：]\s*([^:：]+)[:：]([^:：]*)[:：](.*)$/iu.exec(
    value,
  );
  if (!parts || /[\r\n]/.test(value)) return null;
  const [, host, portText, username, password] = parts;
  const destPort = parsePastedPort(portText);
  if (destPort === null || !/^[\p{L}\p{N}._-]+$|^\[[\da-f:.]+\]$/iu.test(host)) return null;
  try {
    new URL(`http://${host}`);
  } catch {
    return null;
  }
  const destAddress = host.startsWith('[') ? host.slice(1, -1) : host;
  return { destAddress, destPort, username, password };
}

export type ExpiryLevel = 'none' | 'ok' | 'soon' | 'expired';

const SOON_MS = 3 * 86_400_000;

// expiryLevel matches the daily reminder job: within 3 days = soon.
export function expiryLevel(expiryTime: number, now: number): ExpiryLevel {
  if (!expiryTime || expiryTime <= 0) return 'none';
  if (expiryTime <= now) return 'expired';
  if (expiryTime - now < SOON_MS) return 'soon';
  return 'ok';
}
