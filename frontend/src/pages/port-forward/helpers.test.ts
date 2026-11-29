import { describe, expect, it } from 'vitest';

import {
  expiryLevel,
  groupForwardRules,
  inboundAlreadyBound,
  parsePastedPort,
  whitelistMode,
} from './helpers';
import type { ForwardRule } from './types';

const rule = (over: Partial<ForwardRule>): ForwardRule => ({
  id: 0,
  inboundTag: 'in-1000-tcp',
  destType: 'socks',
  destAddress: '1.2.3.4',
  destPort: 1080,
  enable: true,
  domainLimit: false,
  expiryTime: 0,
  checkedAt: 0,
  checkOk: false,
  checkMs: 0,
  ...over,
});

describe('groupForwardRules', () => {
  it('shows all bindings of a rule together while retaining separate legacy rows', () => {
    const existing = [
      rule({ id: 1 }),
      rule({ id: 2, groupKey: 'group' }),
      rule({ id: 3, groupKey: 'group' }),
    ];
    expect(groupForwardRules(existing).map(({ bindings }) => bindings.map(({ id }) => id))).toEqual(
      [[1], [2, 3]],
    );
  });
});

describe('inboundAlreadyBound', () => {
  const existing = [rule({ id: 1, inboundTag: 'in-1000-tcp' })];
  const inbound = { id: 50, tag: 'in-1000-tcp' };
  it('flags a new rule binding an already-bound inbound', () => {
    expect(inboundAlreadyBound(existing, inbound, null)).toBe(true);
  });
  it('does not flag when editing the same rule', () => {
    expect(inboundAlreadyBound(existing, inbound, existing[0])).toBe(false);
  });
  it('matches renamed inbounds by ID and excludes bindings in the same group', () => {
    const grouped = rule({ id: 2, groupKey: 'group', inboundId: inbound.id });
    const renamed = { ...inbound, tag: 'renamed' };
    expect(inboundAlreadyBound([grouped], renamed, null)).toBe(true);
    expect(inboundAlreadyBound([grouped], renamed, rule({ id: 3, groupKey: 'group' }))).toBe(false);
    expect(inboundAlreadyBound(existing, renamed, null)).toBe(false);
  });
});

describe('whitelistMode', () => {
  it('is off when the switch is off regardless of domains', () => {
    expect(whitelistMode({ domainLimit: false, domains: 'domain:x.com' })).toBe('off');
  });
  it('falls back to global when custom list is blank', () => {
    expect(whitelistMode({ domainLimit: true, domains: ' \n ' })).toBe('global');
    expect(whitelistMode({ domainLimit: true })).toBe('global');
  });
  it('is custom when a list is present', () => {
    expect(whitelistMode({ domainLimit: true, domains: 'domain:a.com' })).toBe('custom');
  });
});

describe('expiryLevel', () => {
  const now = 1_700_000_000_000;
  const day = 86_400_000;
  it('none for unset', () => {
    expect(expiryLevel(0, now)).toBe('none');
  });
  it('expired at or before now', () => {
    expect(expiryLevel(now, now)).toBe('expired');
    expect(expiryLevel(now - 1, now)).toBe('expired');
  });
  it('soon inside 3 days, ok at 3 days or beyond', () => {
    expect(expiryLevel(now + 2 * day, now)).toBe('soon');
    expect(expiryLevel(now + 3 * day, now)).toBe('ok');
  });
});

describe('parsePastedPort', () => {
  it.each([
    ['10001', 10001],
    [' 20002\n', 20002],
    ['３０００３', 30003],
    ['65535', 65535],
    ['0', null],
    ['65536', null],
    ['1.2.3.4:1080', null],
    ['Port: 1080', null],
    ['', null],
  ])('%j -> %j', (text, want) => {
    expect(parsePastedPort(text)).toBe(want);
  });
});
