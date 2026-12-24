import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

import { locale } from '@prusa/connect-ui/i18n';
import { afterEach, beforeAll, describe, expect, it } from 'vitest';

import { APP_CATALOGUES, startLocale } from '../../i18n';
import { setupFaultTextOf } from '../wizard/setup-fault';
import { nameOf, sinceText, underText } from './words';

const KEY = 'app.fractal.network.';
const TECHNICAL = [`${KEY}diagnostics`, `${KEY}interfaces`];

beforeAll(() => {
  startLocale(['en']);
});

const textsOf = (tag: string): [string, string][] =>
  Object.entries(APP_CATALOGUES.get(tag) ?? {}).filter(
    ([key]) =>
      key.startsWith(KEY) && !TECHNICAL.some((one) => key.startsWith(one)),
  );

describe('the words of the page', () => {
  // ADR-20261222-ayn rule 5.
  it.each([
    ['title', 'Fractal'],
    ['relation.above', 'Server above'],
    ['fact.servers', 'Servers below'],
    ['state.lost', 'Connection lost'],
  ])('call %s "%s"', (key, text) => {
    expect(APP_CATALOGUES.get('en')?.[`${KEY}${key}`]).toBe(text);
  });

  it('have no second name for a server, a connection or the network', () => {
    const second =
      /\b(sites?|instances?|hubs?|parents?|child(ren)?|lea(f|ves)|peers?|hosts?|machines?|uplinks?|tunnels?|trees?|fleets?|federation)\b/i;

    expect(
      textsOf('en').filter(
        // The two ways to look at the servers are a tree and a map.
        ([key, text]) =>
          key !== `${KEY}view.tree` &&
          key !== `${KEY}map.group` &&
          second.test(text),
      ),
    ).toEqual([]);
  });

  // Rule 6.
  it.each([
    ['en', /\b(nodes?|links?)\b/i],
    ['cs', /\b(uz(el|lu|lem|ly|lů)|link(u|y|em|ů)?)\b/i],
  ])('say node and link only under Diagnostics, in %s', (tag, technical) => {
    const texts = textsOf(tag);

    expect(texts.length).toBeGreaterThan(50);
    expect(texts.filter(([, text]) => technical.test(text))).toEqual([]);
  });
});

// Rules 5, 6 and 24.
describe('the faults of the wizard', () => {
  afterEach(() => {
    locale.set('en');
  });

  const REGISTRY = fileURLToPath(
    new URL('../../../../../docs/errors/error-codes.json', import.meta.url),
  );
  const linkCodes = async (): Promise<string[]> => [
    ...new Set(
      (await readFile(REGISTRY, 'utf8')).match(/core\.[a-z]+\/LINK_[A-Z_]+/g),
    ),
  ];
  const faultOf = (code: string) => ({
    code,
    status: 409,
    params: {},
    message: 'the English line of the server',
    traceId: undefined,
  });

  it('each have advice of their own, in both languages', async () => {
    const codes = await linkCodes();
    expect(codes.length).toBeGreaterThan(12);
    const other = setupFaultTextOf(faultOf('core.resource/LINK_NOT_KNOWN'));

    for (const code of [
      ...codes,
      'core.validation/MODULE_NOT_OFFERED',
      'core.validation/REQUEST_INVALID',
    ]) {
      const read = ['en', 'cs'].map((tag) => {
        locale.set(tag);

        return setupFaultTextOf(faultOf(code));
      });
      const [english, czech] = read;

      expect(english?.title, code).not.toBe(other.title);
      expect(czech?.title, code).not.toBe(english?.title);
      expect(czech?.action, code).not.toBe(english?.action);
      for (const { title, action } of read) {
        expect(`${title} ${action ?? ''}`, code).not.toMatch(
          /\b(tls|revoke|location|link|node|host|machine)\b|app\.fractal/i,
        );
      }
    }
  });

  it('keep the code and the line of the server', () => {
    expect(
      setupFaultTextOf(faultOf('core.resource/LINK_PORT_REFUSED')),
    ).toMatchObject({
      code: 'core.resource/LINK_PORT_REFUSED',
      detail: 'the English line of the server',
    });
  });

  it('are described in general when this page does not know the code', () => {
    locale.set('cs');

    expect(
      setupFaultTextOf(faultOf('core.resource/LINK_NOT_KNOWN')).title,
    ).toBe('Tento server to nemohl provést');
  });
});

describe('sinceText', () => {
  const now = Date.parse('2026-12-22T10:00:00Z');

  it.each([
    ['2026-12-22T10:00:20Z', 'now'],
    ['2026-12-22T09:01:00Z', '59 minutes ago'],
    ['2026-12-22T08:30:00Z', '1 hour ago'],
    ['2026-12-19T09:00:00Z', '3 days ago'],
  ])('reads %s as %s', (iso, text) => {
    expect(sinceText(iso, now)).toBe(text);
  });
});

it('names a server above that has not said its name', () => {
  expect(nameOf({ name: '', relation: 'above' })).toBe('Server above');
  expect(nameOf({ name: 'hq', relation: 'above' })).toBe('hq');
});

it('leaves out the servers where there is none', () => {
  expect(underText(0, 1)).toBe('1 printer');
  expect(underText(2, 3)).toBe('2 servers · 3 printers');
  expect(underText(0, 0)).toBe('0 printers');
  // A server that reported nothing yet may have printers.
  expect(underText(0, undefined)).toBe('Printers not known yet');
});
