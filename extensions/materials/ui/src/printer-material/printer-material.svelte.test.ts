import type { Device, ReadonlyFleet } from '@prusa/connect-ui/domain';
import { toast, Toaster } from '@prusa/connect-ui/primitives';
import { createRawSnippet } from 'svelte';
import { describe, expect, it, onTestFinished, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import setup from '../index';
import type { LoadOutcome } from './load-pick';
import LoadPicker from './load-picker.svelte';
import PrinterMaterial from './printer-material.svelte';
import { type Answer, gate, type Stub, stubHost } from '../test/host';

// The Tools tab of the printer page, over the module's own setup, as
// the app mounts it in the device-tab slot.

const NS = 'com.github.aux.prusa3d.materials';
const M = `/api/v1/modules/${NS}`;
const TOOLS = `${M}/printers/core/tools`;

const assignment = (extra: Record<string, unknown> = {}) => ({
  device_id: 'core',
  tool_id: '0',
  material_uuid: 'a',
  material_source: 'catalogue',
  material_name: 'Galaxy Black',
  brand_name: 'Prusament',
  type: 'PLA',
  abbreviation: 'PLA',
  color_rgba: '#3d3e3dff',
  by: 'person',
  updated_at: '2026-11-02T10:00:00Z',
  ...extra,
});

/** What a printer reports with no name: the abbreviation and the type only. */
const bare = (extra: Record<string, unknown> = {}) =>
  assignment({
    material_uuid: '',
    material_source: '',
    material_name: '',
    brand_name: '',
    type: 'PETG',
    abbreviation: 'PETG',
    color_rgba: '',
    by: 'printer',
    ...extra,
  });

const reported = (extra: Record<string, unknown> = {}) => ({
  abbreviation: 'PETG',
  instance_uuid: '',
  package_uuid: '',
  material_uuid: '',
  type: 'PETG',
  color_rgba: '',
  ...extra,
});

const tool = (
  id: string,
  extra: Record<string, unknown> = {},
): Record<string, unknown> => ({
  id,
  assignment: null,
  reported: null,
  from_nfc: false,
  assign: '',
  unassign: '',
  kind: id.includes('.') ? 'slot' : 'head',
  active: false,
  nozzle: {},
  ...extra,
});

const printer = (
  tools: ReturnType<typeof tool>[],
  extra: Record<string, unknown> = {},
): Answer => ({
  status: 200,
  body: {
    id: 'core',
    name: 'Core One',
    connected: true,
    state: 'IDLE',
    may_operate: true,
    tools,
    ...extra,
  },
});

const row = (uuid: string, spools: number) => ({
  uuid,
  name: `PLA ${uuid}`,
  brand_name: 'Prusament',
  class: 'FFF',
  type: 'PLA',
  color_rgba: '#ff0000ff',
  is_favourite: false,
  is_custom: false,
  spools,
  assigned_spools: 0,
  remaining_g: spools * 400,
  free_g: spools * 400,
});

const detail = (uuid: string, spools: number) => ({
  ...row(uuid, spools),
  material: {
    uuid,
    slug: `pla-${uuid}`,
    brand_slug: 'prusament',
    name: `PLA ${uuid}`,
    class: 'FFF',
    type: 'PLA',
    abbreviation: 'PLA',
    color_rgba: '#ff0000ff',
  },
  packages: [],
});

const spool = (id: number, extra: Record<string, unknown> = {}) => ({
  id,
  uuid: `00000000-0000-0000-0000-00000000000${String(id)}`,
  source: 'manual',
  material_uuid: 'a',
  material_source: 'catalogue',
  material_name: 'PLA a',
  brand_name: 'Prusament',
  class: 'FFF',
  type: 'PLA',
  color_rgba: '#ff0000ff',
  full_weight_g: 1000,
  remaining_weight_g: 400,
  location: '',
  notes: '',
  created_by: 'user:demo',
  created_at: '2026-10-28T10:00:00Z',
  updated_at: '2026-10-28T10:00:00Z',
  tool: null,
  ...extra,
});

const refused = (
  status: number,
  code: string,
  params: Record<string, unknown> = {},
): Answer => ({
  status,
  contentType: 'application/problem+json',
  body: { code, status, title: code, detail: 'refused', params },
});

const started = (
  routed: Record<string, readonly Answer[]>,
  fleet?: ReadonlyFleet,
): Stub => {
  const stub = stubHost([{ status: 200, body: {} }], {
    ...(fleet === undefined ? {} : { fleet }),
    routed: {
      [`${M}/catalogue`]: [
        { status: 200, body: { loaded: true, import: { phase: 'idle' } } },
      ],
      [`${M}/types`]: [{ status: 200, body: { types: ['PLA'] } }],
      [`${M}/catalogue/brands`]: [{ status: 200, body: { brands: [] } }],
      [`${M}/locations`]: [{ status: 200, body: { locations: [] } }],
      [`${M}/materials`]: [
        {
          status: 200,
          body: {
            rows: [row('a', 2), row('b', 0)],
            total: 2,
            stock_g: 800,
            stock_spools: 2,
          },
        },
      ],
      [`${M}/materials/a`]: [{ status: 200, body: detail('a', 2) }],
      [`${M}/materials/b`]: [{ status: 200, body: detail('b', 0) }],
      ...routed,
    },
  });
  void setup(stub.host);

  return stub;
};

const draw = async (stub: Stub): Promise<void> => {
  const component = stub.registered.deviceTab.tools;
  expect(component).toBeDefined();
  await render(component!, { deviceId: 'core' });
};

const rows = (): NodeListOf<Element> =>
  document.querySelectorAll('[data-part="tool"]');

const sent = (stub: Stub, method: string): unknown[] =>
  stub.calls
    .filter((c) => c.method === method && c.url.startsWith(`${TOOLS}/`))
    .map((c) =>
      c.body === undefined ? undefined : (JSON.parse(c.body) as unknown),
    );

describe('the material section', () => {
  it('says how many kilograms can still be loaded', async () => {
    started({
      [TOOLS]: [printer([tool('0')])],
      // One of the two spools of a is on a printer.
      [`${M}/materials`]: [
        {
          status: 200,
          body: {
            rows: [
              { ...row('a', 2), assigned_spools: 1, free_g: 400 },
              row('b', 0),
            ],
            total: 2,
            stock_g: 800,
            stock_spools: 2,
          },
        },
      ],
    });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await page.getByTestId('filament-position').click();

    const stocked = page.getByRole('button', { name: /^PLA a/ });
    await expect.element(stocked).toBeVisible();
    expect(stocked.element().textContent).toContain(
      'Prusament · PLA · 1 spool · 0.4 kg available',
    );
    expect(
      page.getByRole('button', { name: /^PLA b/ }).element().textContent,
    ).not.toContain('kg');
  });

  it('selects a catalogue material and spool in the compact header', async () => {
    const stub = started({
      [TOOLS]: [printer([tool('0')])],
      [`${M}/materials/a/spools`]: [
        {
          status: 200,
          body: { spools: [spool(7)], total: 1 },
        },
      ],
      [`${TOOLS}/0`]: [{ status: 200, body: assignment({ spool_id: 7 }) }],
    });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await page.getByTestId('filament-position').click();
    await page.getByRole('button', { name: /^PLA a/ }).click();

    const spoolPicker = page.getByRole('combobox', {
      name: 'Spool',
      exact: true,
    });
    await spoolPicker.click();
    await page.getByRole('option', { name: /Spool #7/ }).click();
    expect(spoolPicker.element().textContent).toContain('Spool #7 · 400');

    await page.getByRole('button', { name: 'Confirm selection' }).click();
    await expect.poll(() => sent(stub, 'PUT')).toEqual([{ spool_id: 7 }]);
  });

  describe('a selection during a load', () => {
    /** The printer page's fleet, with the state a test moves. */
    const fleetOf = (live: { state: string }): ReadonlyFleet => ({
      devices: [],
      loading: false,
      loaded: true,
      error: undefined,
      device: () =>
        ({
          id: 'core',
          connected: true,
          state: { '/state': live.state },
        }) as unknown as Device,
    });
    const choice = (state: string, extra: Record<string, unknown> = {}) => ({
      load_id: 'load-1',
      material_uuid: 'b',
      material_name: 'PLA b',
      state,
      ...extra,
    });
    const busy = (pending?: Record<string, unknown>) =>
      printer(
        [
          tool('0', {
            assign: 'busy',
            load_id: 'load-1',
            unassign: 'busy',
            reported: reported({ abbreviation: '' }),
            ...(pending ? { pending } : {}),
          }),
        ],
        { state: 'BUSY' },
      );
    const done = (pending: Record<string, unknown>, abbreviation = 'PLA') =>
      printer(
        [
          tool('0', {
            load_id: 'load-1',
            reported: reported({ abbreviation }),
            pending,
            ...(pending.state === 'assigned'
              ? { assignment: assignment({ material_uuid: 'b' }) }
              : {}),
          }),
        ],
        { load_finished: true },
      );

    /**
     * Opens the picker on the tool, picks PLA b for the load, and answers as
     * the module does: 202 and the choice waiting. `server` is the tools the
     * module answers from then on; a test sets its first entry.
     */
    const pick = async (
      compact: boolean,
      cancel: Answer = { status: 204, body: {} },
    ) => {
      const live = $state({ state: 'BUSY' });
      const server: Answer[] = [busy()];
      const stub = started(
        {
          [TOOLS]: server,
          [`${TOOLS}/0`]: [{ status: 202, body: choice('waiting') }],
          [`${TOOLS}/0/pending`]: [cancel],
        },
        fleetOf(live),
      );
      await render(PrinterMaterial, { deviceId: 'core', compact });
      await open(compact);
      await page.getByRole('button', { name: /^PLA b/ }).click();
      server[0] = busy(choice('waiting'));
      await page.getByRole('button', { name: 'Select for this load' }).click();
      await expect.element(waiting()).toBeVisible();
      expect(sent(stub, 'PUT')).toEqual([
        { material_uuid: 'b', after_load: 'load-1' },
      ]);

      return { live, server, stub };
    };
    const open = async (compact: boolean) => {
      if (compact) await page.getByTestId('filament-position').click();
      else
        await page.getByRole('button', { name: 'Assign', exact: true }).click();
    };
    const waiting = () =>
      page.getByText(
        'When the printer finishes the load, Materials checks the tool and assigns your selection if the rules allow it. You can close this.',
      );
    const discarded = () => page.getByText('Selection discarded.');
    const dismissed = (stub: Stub) =>
      stub.calls.filter(
        (c) => c.method === 'DELETE' && c.url.endsWith(`${TOOLS}/0/pending`),
      );

    it.each([true, false])(
      'closes once the module assigns it (compact=%s)',
      async (compact) => {
        const { live, server, stub } = await pick(compact);
        server[0] = done(choice('assigned'));
        live.state = 'IDLE';
        await expect.element(waiting()).not.toBeInTheDocument();
        await expect.element(discarded()).not.toBeInTheDocument();
        expect(sent(stub, 'PUT')).toHaveLength(1);
      },
    );

    it('shows why the module discarded it, and offers the picker again', async () => {
      const { live, server, stub } = await pick(true);
      server[0] = done(
        choice('discarded', { reason: 'reported-loaded' }),
        'PETG',
      );
      live.state = 'IDLE';
      await expect.element(discarded()).toBeVisible();
      await expect
        .element(page.getByText(/the printer reports \(PETG\)/))
        .toBeVisible();
      await page.getByRole('button', { name: 'Choose again' }).click();
      await expect.poll(() => dismissed(stub)).toHaveLength(1);
      await expect.element(discarded()).not.toBeInTheDocument();
      await expect
        .element(page.getByRole('button', { name: /^PLA b/ }))
        .toBeVisible();
    });

    it('says the load was interrupted', async () => {
      const { live, server } = await pick(true);
      server[0] = printer(
        [
          tool('0', {
            pending: choice('discarded', { reason: 'load-interrupted' }),
          }),
        ],
        { state: 'PRINTING' },
      );
      live.state = 'PRINTING';
      await expect.element(discarded()).toBeVisible();
      await expect
        .element(
          page.getByText(
            'The printer did not finish. Check the material on the printer.',
          ),
        )
        .toBeVisible();
    });

    it('cancels it on the server', async () => {
      const { stub } = await pick(true);
      await page.getByRole('button', { name: 'Cancel selection' }).click();
      await expect.poll(() => dismissed(stub)).toHaveLength(1);
      await expect.element(waiting()).not.toBeInTheDocument();
      await expect
        .element(page.getByRole('button', { name: 'Select for this load' }))
        .toBeVisible();
    });

    it.each(['Escape', 'close button'])(
      'still shows it after the popover closes by %s and opens again',
      async (how) => {
        const { stub } = await pick(true);
        if (how === 'Escape') await userEvent.keyboard('{Escape}');
        else
          await page
            .getByRole('button', { name: 'Close', exact: true })
            .click();
        await expect.element(waiting()).not.toBeInTheDocument();
        await open(true);
        await expect.element(waiting()).toBeVisible();
        await expect.element(page.getByText('PLA b')).toBeVisible();
        expect(dismissed(stub)).toEqual([]);
      },
    );

    it('reads the tools again until the module settles a finished load', async () => {
      const { live, server, stub } = await pick(true);
      const reads = () =>
        stub.calls.filter((c) => c.method === 'GET' && c.url.endsWith(TOOLS))
          .length;
      server[0] = done(choice('waiting'));
      live.state = 'IDLE';
      const before = reads();
      await expect.poll(reads).toBeGreaterThan(before);
      server[0] = done(choice('assigned'));
      await expect.element(waiting()).not.toBeInTheDocument();
      await expect.element(discarded()).not.toBeInTheDocument();
    });

    it('shows a choice the module no longer keeps as discarded', async () => {
      const { live, server } = await pick(true);
      server[0] = printer([tool('0', { reported: reported() })]);
      live.state = 'IDLE';
      await expect.element(discarded()).toBeVisible();
    });

    it('keeps it when the cancel fails', async () => {
      const { stub } = await pick(
        true,
        refused(503, 'core.module/UNAVAILABLE'),
      );
      await page.getByRole('button', { name: 'Cancel selection' }).click();
      await expect.poll(() => dismissed(stub)).toHaveLength(1);
      await expect
        .poll(() => document.body.textContent)
        .toContain('core.module/UNAVAILABLE');
      await expect.element(waiting()).toBeVisible();
    });

    it('picks again for the load that runs now', async () => {
      const { live, server, stub } = await pick(true);
      server[0] = printer(
        [
          tool('0', {
            assign: 'busy',
            load_id: 'load-2',
            unassign: 'busy',
            reported: reported({ abbreviation: '' }),
            pending: choice('discarded', { reason: 'load-interrupted' }),
          }),
        ],
        { state: 'BUSY' },
      );
      live.state = 'MANIPULATING';
      await expect.element(discarded()).toBeVisible();
      await page.getByRole('button', { name: 'Choose again' }).click();
      await page.getByRole('button', { name: /^PLA b/ }).click();
      await page.getByRole('button', { name: 'Select for this load' }).click();
      await expect.poll(() => sent(stub, 'PUT')).toHaveLength(2);
      expect(sent(stub, 'PUT')[1]).toEqual({
        material_uuid: 'b',
        after_load: 'load-2',
      });
    });

    it('sends a plain assign once the load it opened in finished', async () => {
      const live = $state({ state: 'BUSY' });
      const server: Answer[] = [busy()];
      const stub = started(
        {
          [TOOLS]: server,
          [`${TOOLS}/0`]: [{ status: 200, body: assignment() }],
        },
        fleetOf(live),
      );
      await render(PrinterMaterial, { deviceId: 'core', compact: true });
      await open(true);
      await page.getByRole('button', { name: /^PLA b/ }).click();
      await expect
        .element(page.getByRole('button', { name: 'Select for this load' }))
        .toBeVisible();
      server[0] = printer(
        [
          tool('0', {
            load_id: 'load-1',
            reported: reported({ abbreviation: 'PLA' }),
          }),
        ],
        { load_finished: true },
      );
      live.state = 'IDLE';
      await page.getByRole('button', { name: 'Confirm selection' }).click();
      await expect
        .poll(() => sent(stub, 'PUT'))
        .toEqual([{ material_uuid: 'b' }]);
    });

    it('shows it on the tile, with why the module discarded it', async () => {
      const { live, server } = await pick(false);
      await userEvent.keyboard('{Escape}');
      await expect
        .element(page.getByText('Selected for this load: PLA b'))
        .toBeVisible();
      server[0] = done(choice('discarded', { reason: 'not-loaded' }), 'PLA');
      live.state = 'IDLE';
      await expect.element(page.getByText('Not assigned: PLA b')).toBeVisible();
      await expect
        .element(
          page.getByText(
            'The printer did not change the filament, so Materials did not assign the selection.',
          ),
        )
        .toBeVisible();
    });

    it('keeps it through a read that failed', async () => {
      const { live, server } = await pick(true);
      server[0] = refused(503, 'core.module/UNAVAILABLE');
      live.state = 'MANIPULATING';
      await expect
        .poll(() => document.body.textContent)
        .toContain('core.module/UNAVAILABLE');
      await expect.element(waiting()).toBeVisible();
      await expect.element(discarded()).not.toBeInTheDocument();
    });
  });

  it('lists favourites, then the catalogue, from one search', async () => {
    const stub = started({
      [TOOLS]: [printer([tool('0')])],
      [`${M}/materials`]: [
        {
          status: 200,
          body: {
            rows: [{ ...row('a', 2), is_favourite: true }, row('b', 0)],
            total: 2,
            stock_g: 800,
            stock_spools: 2,
          },
        },
      ],
    });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await page.getByTestId('filament-position').click();
    await page.getByRole('searchbox').fill('Prusa');

    await expect
      .element(page.getByRole('heading', { name: 'Favourites' }))
      .toBeVisible();
    await expect
      .element(page.getByRole('heading', { name: 'Catalogue' }))
      .toBeVisible();
    const buttons = [
      ...document.querySelectorAll(
        '[data-part="header-material-assignment"] button',
      ),
    ].map((b) => b.textContent.trim());
    expect(buttons[0]).toContain('Use printer reading');
    expect(buttons.findIndex((x) => x.startsWith('PLA a'))).toBeLessThan(
      buttons.findIndex((x) => x.startsWith('PLA b')),
    );

    const asked = stub.calls
      .map((c) => new URL(c.url, 'http://x'))
      .filter((u) => u.pathname === `${M}/materials`);
    const searched = asked.filter((u) => u.searchParams.get('q') === 'Prusa');
    expect(searched).toHaveLength(1);
    expect(searched[0]!.searchParams.has('favourites')).toBe(false);
    expect(searched[0]!.searchParams.has('in_stock')).toBe(false);
    expect(
      page.getByRole('button', { name: 'Full catalogue' }).query(),
    ).toBeNull();
    expect(page.getByRole('tab').query()).toBeNull();
  });

  it('previews five catalogue rows until asked, searched or filtered', async () => {
    const stub = started({
      [TOOLS]: [printer([tool('0')])],
      [`${M}/materials`]: [
        {
          status: 200,
          body: {
            rows: ['a', 'b', 'c', 'd', 'e', 'f', 'g'].map((u) => row(u, 0)),
            total: 7,
            stock_g: 0,
            stock_spools: 0,
          },
        },
      ],
    });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await page.getByTestId('filament-position').click();
    const names = (): string[] =>
      [
        ...document.querySelectorAll(
          '[data-part="header-material-assignment"] .choice > button:first-child',
        ),
      ].map((b) => b.textContent.trim());
    await expect.poll(() => names().length).toBe(6);
    expect(names()[5]).toContain('PLA e');

    await page.getByRole('button', { name: 'Show more' }).click();
    await expect.poll(() => names().length).toBe(8);
    expect(page.getByRole('button', { name: 'Show more' }).query()).toBeNull();

    // The colour wheel and the selects are on screen without opening anything.
    await page.getByRole('button', { name: 'Black' }).click();
    await expect
      .poll(() =>
        stub.calls.some(
          (c) =>
            new URL(c.url, 'http://x').searchParams.get('color') === 'black',
        ),
      )
      .toBe(true);
    await expect
      .element(page.getByRole('button', { name: 'Black' }))
      .toHaveAttribute('aria-pressed', 'true');
    await expect
      .element(page.getByRole('button', { name: 'Clear filters' }))
      .toBeVisible();
    await page.getByRole('button', { name: 'Clear filters' }).click();
    await expect
      .element(page.getByRole('button', { name: 'Black' }))
      .toHaveAttribute('aria-pressed', 'false');
  });

  it('stars a material from its row', async () => {
    const stub = started({
      [TOOLS]: [printer([tool('0')])],
      [`${M}/favourites/b`]: [{ status: 204, body: undefined }],
    });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await page.getByTestId('filament-position').click();
    const star = page.getByRole('button', { name: 'Favourite: PLA b' });
    await star.click();

    await expect
      .poll(() =>
        stub.calls.some(
          (c) => c.method === 'PUT' && c.url === `${M}/favourites/b`,
        ),
      )
      .toBe(true);
    await expect.element(star).toHaveAttribute('aria-pressed', 'true');
    await expect
      .element(page.getByRole('heading', { name: 'Favourites' }))
      .toBeVisible();
  });

  it('gives the tool back to the printer reading', async () => {
    const stub = started({
      [TOOLS]: [
        printer([
          tool('0', { assignment: assignment(), reported: reported() }),
        ]),
      ],
      [`${TOOLS}/0`]: [{ status: 204, body: undefined }],
    });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await page.getByTestId('filament-position').click();
    const confirm = page.getByRole('button', { name: 'Confirm selection' });
    await page.getByRole('button', { name: /^Use printer reading/ }).click();
    await confirm.click();

    await expect.poll(() => sent(stub, 'DELETE')).toEqual([undefined]);
  });

  it('keeps Confirm off while the tool already follows the printer', async () => {
    started({ [TOOLS]: [printer([tool('0', { reported: reported() })])] });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await page.getByTestId('filament-position').click();

    await expect
      .element(page.getByRole('button', { name: 'Confirm selection' }))
      .toBeDisabled();
  });

  // A reason the module may add later is not a filament change.
  it('gives a refusal it does not know the generic reason in the compact header', async () => {
    started({
      [TOOLS]: [printer([tool('0', { assign: 'something-new' })])],
    });
    await render(PrinterMaterial, { deviceId: 'core', compact: true });

    await expect
      .element(page.getByTestId('filament-position'))
      .toHaveAttribute(
        'title',
        "The material on this tool cannot be changed in the printer's current state.",
      );
  });

  // A cell of the Tools table holds the chip of its own tool, and the plain
  // reading stands in for a tool the module does not list.
  it('draws only the chip of the tool a table cell asks for', async () => {
    started({ [TOOLS]: [printer([tool('0'), tool('1')])] });
    await render(PrinterMaterial, {
      deviceId: 'core',
      compact: true,
      toolId: '1',
      fallback: createRawSnippet(() => ({
        render: () => '<span>plain</span>',
      })),
    });

    await expect
      .element(page.getByTestId('filament-position'))
      .toHaveAttribute('data-tool', '1');
    expect(page.getByTestId('filament-position').elements()).toHaveLength(1);
  });

  it('falls back to the plain reading for a tool it does not list', async () => {
    started({ [TOOLS]: [printer([tool('0')])] });
    await render(PrinterMaterial, {
      deviceId: 'core',
      compact: true,
      toolId: '7',
      fallback: createRawSnippet(() => ({
        render: () => '<span>plain</span>',
      })),
    });

    await expect.element(page.getByText('plain')).toBeVisible();
  });

  it('draws one row per tool, with what is on it', async () => {
    const stub = started({
      [TOOLS]: [
        printer([
          tool('0', { assignment: assignment({ spool_id: 7 }) }),
          tool('0.1', {
            assignment: bare({ tool_id: '0.1' }),
            reported: reported(),
          }),
        ]),
      ],
      [`${M}/materials/a/spools`]: [
        {
          status: 200,
          body: {
            spools: [
              spool(7, {
                remaining_weight_g: 400,
                tool: { device_id: 'core', tool_id: '0' },
              }),
            ],
            total: 1,
          },
        },
      ],
    });
    await draw(stub);

    await expect.element(page.getByText('Galaxy Black')).toBeVisible();
    expect(rows()).toHaveLength(2);
    await expect.element(page.getByText('Tool 1')).toBeVisible();
    await expect
      .element(page.getByText('Slot 2', { exact: true }))
      .toBeVisible();
    // A spool on the tool is marked and weighed; a bare report names no
    // material, and its circle shows the type.
    await expect.element(page.getByTitle('From Materials')).toBeVisible();
    await expect.element(page.getByText('No material assigned')).toBeVisible();
    await expect.element(page.getByText('400 / 1,000 g')).toBeVisible();
    await expect
      .element(page.getByText('PETG', { exact: true }).first())
      .toBeVisible();
    await expect
      .element(page.getByRole('button', { name: 'Change' }).first())
      .toBeEnabled();
  });

  it('draws no weight for a tagged spool whose printer reported none', async () => {
    const stub = started({
      [TOOLS]: [
        printer([tool('0', { assignment: assignment({ spool_id: 7 }) })]),
      ],
      [`${M}/materials/a/spools`]: [
        {
          status: 200,
          body: {
            spools: [
              spool(7, {
                source: 'printer',
                full_weight_g: undefined,
                remaining_weight_g: 0,
              }),
            ],
            total: 1,
          },
        },
      ],
    });
    await draw(stub);

    await expect.element(page.getByTitle('From Materials')).toBeVisible();
    // The spool is read after the tools, so the weight would follow them.
    await expect
      .poll(() => stub.calls.filter((c) => c.url.includes('/spools')).length)
      .toBe(1);
    await new Promise((resolve) => setTimeout(resolve, 100));
    await expect
      .element(page.getByText('0 g', { exact: true }))
      .not.toBeInTheDocument();
  });

  it('shows what the tag says is left of a spool Materials does not hold', async () => {
    const stub = started({
      [TOOLS]: [
        printer([
          tool('0', {
            from_nfc: true,
            reported: reported({
              abbreviation: 'PLA',
              instance_uuid: 'tag-1',
              full_weight_g: 1000,
              consumed_weight_g: 595,
            }),
          }),
        ]),
      ],
    });
    await draw(stub);

    await expect.element(page.getByText('405 / 1,000 g')).toBeVisible();
    await expect
      .element(page.getByRole('button', { name: 'Add to Materials' }))
      .toBeVisible();
  });

  it('shows what is left of the one tool of a printer and unloads it', async () => {
    const stub = started({
      [TOOLS]: [
        printer([
          tool('0', {
            assignment: assignment({ spool_id: 7 }),
            reported: reported({ abbreviation: 'PLA', type: 'PLA' }),
            nozzle: { diameter_mm: 0.4, high_flow: true, hardened: false },
          }),
        ]),
      ],
      [`${M}/materials/a/spools`]: [
        {
          status: 200,
          body: {
            spools: [spool(7, { remaining_weight_g: 967 })],
            total: 1,
          },
        },
      ],
      '/api/v1/devices/core/commands': [{ status: 200, body: { ok: true } }],
    });
    await draw(stub);

    await expect.element(page.getByText('Extruder')).toBeVisible();
    await expect.element(page.getByText('967 / 1,000 g')).toBeVisible();
    // The Tools table of the printer page shows the nozzle and its flags.
    await expect
      .element(page.getByText('Tool settings'))
      .not.toBeInTheDocument();
    await expect
      .element(page.getByText('Material details'))
      .not.toBeInTheDocument();

    await page.getByRole('button', { name: 'Unload' }).click();
    await expect
      .poll(() =>
        stub.calls.find((c) => c.url === '/api/v1/devices/core/commands'),
      )
      .toBeDefined();
    const command = stub.calls.find(
      (c) => c.url === '/api/v1/devices/core/commands',
    );
    expect(JSON.parse(command?.body ?? '{}')).toMatchObject({
      verb: 'core.command.unload_filament',
    });
  });

  it('offers Unload on the active tool of several, as the printer unloads that one', async () => {
    const stub = started({
      [TOOLS]: [
        printer(
          ['0', '1', '2'].map((id) =>
            tool(id, {
              reported: reported({ abbreviation: 'PLA' }),
              active: id === '1',
            }),
          ),
        ),
      ],
    });
    await draw(stub);

    await expect
      .element(page.getByRole('button', { name: 'Unload' }))
      .toBeEnabled();
    expect(rows()).toHaveLength(3);
    expect(page.getByRole('button', { name: 'Unload' }).all()).toHaveLength(1);
    expect(document.querySelector('[data-tool="1"]')?.textContent).toContain(
      'Unload',
    );
  });

  it('offers Unassign and no Assign while the printer is not connected', async () => {
    const stub = started({
      [TOOLS]: [
        printer([tool('0', { assignment: assignment() })], {
          connected: false,
          state: '',
        }),
      ],
    });
    await draw(stub);

    await expect
      .element(page.getByRole('button', { name: 'Unassign' }))
      .toBeVisible();
    await expect
      .element(page.getByRole('button', { name: 'Change' }))
      .not.toBeInTheDocument();
  });

  it('draws the five slots of an MMU printer, and not its head', async () => {
    // GET /printers/{device}/tools leaves out a head that carries a feeder.
    const stub = started({
      [TOOLS]: [
        printer(['0.0', '0.1', '0.2', '0.3', '0.4'].map((id) => tool(id))),
      ],
    });
    await draw(stub);

    for (const n of [1, 2, 3, 4, 5]) {
      await expect
        .element(page.getByText(`Slot ${String(n)}`, { exact: true }))
        .toBeVisible();
    }
    expect(rows()).toHaveLength(5);
    // One header for the MMU, with one Unload filament for the head.
    await expect.element(page.getByText('MMU', { exact: true })).toBeVisible();
    await expect
      .element(page.getByRole('button', { name: 'Unload filament' }))
      .toBeDisabled();
    await expect.element(page.getByText('Tool 1')).not.toBeInTheDocument();
  });

  it("gives the MMU's Unload filament the generic reason for a refusal it does not know", async () => {
    const stub = started({
      [TOOLS]: [
        printer([
          tool('0.0', { unassign: 'something-new' }),
          ...['0.1', '0.2'].map((id) => tool(id)),
        ]),
      ],
    });
    await draw(stub);

    await expect
      .element(page.getByRole('button', { name: 'Unload filament' }))
      .toBeDisabled();
    await expect
      .element(
        page.getByText(
          "The material on this tool cannot be changed in the printer's current state.",
        ),
      )
      .toBeInTheDocument();
  });

  it('reads the tools again when the printer starts printing', async () => {
    const live = $state({
      devices: [
        { id: 'core', connected: true, state: { '/state': 'IDLE' } },
      ] as unknown as Device[],
    });
    const fleet: ReadonlyFleet = {
      get devices() {
        return live.devices;
      },
      loading: false,
      loaded: true,
      error: undefined,
      device: (id) => live.devices.find((d) => d.id === id),
    };
    const assigned = tool('0', { assignment: assignment() });
    const stub = started(
      {
        [TOOLS]: [
          printer([assigned]),
          printer([{ ...assigned, assign: 'printing', unassign: 'printing' }], {
            state: 'PRINTING',
          }),
        ],
      },
      fleet,
    );
    await draw(stub);
    await expect
      .element(page.getByRole('button', { name: 'Change' }))
      .toBeEnabled();

    live.devices = [
      { id: 'core', connected: true, state: { '/state': 'PRINTING' } },
    ] as unknown as Device[];

    await expect
      .element(page.getByText(/Cannot assign material while printing/))
      .toBeInTheDocument();
    await expect
      .element(page.getByRole('button', { name: 'Change' }))
      .toBeDisabled();
    expect(stub.calls.filter((c) => c.url === TOOLS)).toHaveLength(2);
  });

  it('keeps the newer weight of a spool when an older read lands late', async () => {
    const live = $state({
      devices: [
        { id: 'core', connected: true, state: { '/state': 'IDLE' } },
      ] as unknown as Device[],
    });
    const fleet: ReadonlyFleet = {
      get devices() {
        return live.devices;
      },
      loading: false,
      loaded: true,
      error: undefined,
      device: (id) => live.devices.find((d) => d.id === id),
    };
    let release = (): void => undefined;
    const held = new Promise<void>((resolve) => (release = resolve));
    const weighing = (g: number, wait?: Promise<unknown>): Answer => ({
      status: 200,
      body: { spools: [spool(7, { remaining_weight_g: g })], total: 1 },
      ...(wait === undefined ? {} : { held: wait }),
    });
    const stub = started(
      {
        [TOOLS]: [
          printer([tool('0', { assignment: assignment({ spool_id: 7 }) })]),
        ],
        [`${M}/materials/a/spools`]: [weighing(400, held), weighing(300)],
      },
      fleet,
    );
    await draw(stub);

    live.devices = [
      { id: 'core', connected: true, state: { '/state': 'BUSY' } },
    ] as unknown as Device[];
    await expect.element(page.getByText('300 / 1,000 g')).toBeVisible();

    release();
    await expect
      .poll(() => stub.calls.filter((c) => c.url.includes('/spools')).length)
      .toBe(2);
    await new Promise((resolve) => setTimeout(resolve, 100));
    await expect.element(page.getByText('300 / 1,000 g')).toBeVisible();
  });

  it('draws nothing for a printer the person may not observe', async () => {
    const stub = started({
      [TOOLS]: [refused(404, 'materials/NOT_FOUND')],
    });
    await draw(stub);

    // The reading skeleton is drawn first, so this waits for the answer.
    await expect
      .poll(() => document.querySelector('[data-part="printer-tools"]'))
      .toBe(null);
    expect(stub.calls.map((c) => c.url)).toEqual([TOOLS]);
  });

  it('says why a change is refused while printing and off a tag', async () => {
    const stub = started({
      [TOOLS]: [
        printer(
          [
            tool('0', {
              assignment: assignment(),
              reported: reported({ abbreviation: 'PLA' }),
              assign: 'printing',
              unassign: 'printing',
              active: true,
            }),
            tool('1', {
              assignment: bare({ tool_id: '1', abbreviation: 'PLA' }),
              reported: reported({ abbreviation: 'PLA', instance_uuid: 't' }),
              from_nfc: true,
              assign: 'nfc',
            }),
          ],
          { state: 'PRINTING' },
        ),
      ],
    });
    await draw(stub);

    // The reasons are behind each tile's info mark.
    await expect
      .element(page.getByText(/Cannot assign material while printing/))
      .toBeInTheDocument();
    await expect
      .element(page.getByText(/Cannot unload while printing/))
      .toBeInTheDocument();
    await expect
      .element(
        page.getByText(
          "The printer read the spool's NFC tag, so the tool keeps that spool",
        ),
      )
      .toBeInTheDocument();
    await expect
      .element(page.getByTitle('Read from the spool NFC tag by the printer'))
      .toBeVisible();
    for (const button of page.getByRole('button', { name: 'Change' }).all()) {
      await expect.element(button).toBeDisabled();
    }
    // A connected printer's head unloads rather than unassigns.
    await expect
      .element(page.getByRole('button', { name: 'Unload' }))
      .toBeDisabled();
    await expect
      .element(page.getByRole('button', { name: 'Unassign' }))
      .not.toBeInTheDocument();
  });

  it('names the state a busy refusal comes from when it is not a filament change', async () => {
    const stub = started({
      [TOOLS]: [
        printer([tool('0', { assign: 'busy', unassign: 'busy' })], {
          state: 'ATTENTION',
        }),
      ],
    });
    await draw(stub);

    await expect
      .element(
        page.getByText('Material cannot be changed in printer state Attention'),
      )
      .toBeVisible();
  });

  it('opens the header chip picker in a dialog and assigns the spool picked', async () => {
    const stub = started({
      [TOOLS]: [printer([tool('0')])],
      [`${TOOLS}/0`]: [{ status: 200, body: assignment({ spool_id: 7 }) }],
      [`${M}/materials/a/spools`]: [
        { status: 200, body: { spools: [spool(7)], total: 1 } },
      ],
    });
    await draw(stub);

    await page.getByRole('button', { name: 'Assign' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: /^PLA a/ }).click();
    await dialog.getByRole('combobox', { name: 'Spool', exact: true }).click();
    await page.getByRole('option', { name: /Spool #7/ }).click();
    await dialog.getByRole('button', { name: 'Confirm selection' }).click();

    await expect.poll(() => sent(stub, 'PUT')).toEqual([{ spool_id: 7 }]);
    await expect.element(page.getByRole('dialog')).not.toBeInTheDocument();
  });

  it('adds an unknown NFC spool to Materials once', async () => {
    const nfc = tool('0', {
      assignment: bare({ abbreviation: 'PLA', type: 'PLA' }),
      reported: reported({ abbreviation: 'PLA', instance_uuid: 'tag-1' }),
      from_nfc: true,
      assign: 'nfc',
    });
    const known = {
      ...nfc,
      assignment: assignment({ spool_id: 9, by: 'printer' }),
    };
    const stub = started({
      [TOOLS]: [printer([nfc]), printer([known])],
      [`${TOOLS}/0/spool`]: [{ status: 200, body: spool(9) }],
    });
    await draw(stub);

    const add = page.getByRole('button', { name: 'Add to Materials' });
    await add.dblClick();

    await expect.element(add).not.toBeInTheDocument();
    expect(
      stub.calls.filter(
        (c) => c.method === 'POST' && c.url.endsWith('/tools/0/spool'),
      ),
    ).toHaveLength(1);
  });

  it('shows a non-operator the controls disabled, and why', async () => {
    const stub = started({
      [TOOLS]: [
        printer(
          [
            tool('0', { assignment: assignment() }),
            tool('1', {
              assignment: bare({ tool_id: '1' }),
              reported: reported({ instance_uuid: 'tag-2' }),
              from_nfc: true,
            }),
          ],
          { may_operate: false },
        ),
      ],
    });
    await draw(stub);

    await expect
      .element(
        page.getByText('You need permission to operate this printer').first(),
      )
      .toBeVisible();
    for (const name of ['Change', 'Unassign', 'Add to Materials']) {
      for (const button of page.getByRole('button', { name }).all()) {
        await expect.element(button).toBeDisabled();
      }
    }
  });

  // The app's Filament menu draws this where it lists filament types. The
  // app sends the load, so the picker keeps the choice and hands over a type
  // and a colour.
  describe('the picker of the Filament menu', () => {
    const empty = (extra: Record<string, unknown> = {}) =>
      tool('0', { reported: reported({ abbreviation: '' }), ...extra });
    const kept: Answer = {
      status: 202,
      body: {
        load_id: '',
        material_uuid: 'a',
        material_name: 'PLA a',
        state: 'waiting',
      },
    };
    const mount = async (
      options: {
        toolId?: string;
        action?: 'load' | 'change';
        outcome?: LoadOutcome;
      } = {},
    ) => {
      const picks: unknown[] = [];
      const busy: boolean[] = [];
      let closed = 0;
      const props = {
        deviceId: 'core',
        toolId: options.toolId ?? '0',
        ...(options.action === undefined ? {} : { action: options.action }),
        onpick: (pick: unknown) => {
          picks.push(pick);

          return Promise.resolve<LoadOutcome>(
            options.outcome ?? { kind: 'accepted' },
          );
        },
        onbusy: (writing: boolean) => busy.push(writing),
        onclose: () => {
          closed += 1;
        },
        fallback: createRawSnippet(() => ({
          render: () => '<p>The list of filament types</p>',
        })),
      };
      const { rerender } = await render(LoadPicker, props);

      return {
        picks,
        busy,
        closed: () => closed,
        /** The app's menu moves to another head of the printer. */
        moveTo: (toolId: string) => rerender({ ...props, toolId }),
      };
    };
    const cancelled = (stub: Stub) =>
      stub.calls.filter((c) => c.method === 'DELETE').map((c) => c.url);
    const types = () => page.getByText('The list of filament types');
    /** The tools with a choice kept for the next load of tool 0. */
    const next = (extra: Record<string, unknown>) =>
      printer(
        [
          empty({
            pending: {
              load_id: '',
              material_uuid: 'b',
              material_name: 'PLA b',
              ...extra,
            },
          }),
        ],
        { load_finished: true },
      );

    it('keeps the spool for the next load, then hands over its type and colour', async () => {
      const stub = started({
        [TOOLS]: [printer([empty()])],
        [`${M}/materials/a/spools`]: [
          { status: 200, body: { spools: [spool(7)], total: 1 } },
        ],
        [`${TOOLS}/0`]: [kept],
      });
      const { picks, busy } = await mount();

      await expect
        .element(
          page.getByRole('button', { name: 'Use what the printer reports' }),
        )
        .not.toBeInTheDocument();
      const load = page.getByRole('button', { name: 'Load', exact: true });
      await expect.element(load).toBeDisabled();
      await page.getByRole('button', { name: /^PLA a/ }).click();
      await page.getByRole('combobox', { name: 'Spool', exact: true }).click();
      await page.getByRole('option', { name: /Spool #7/ }).click();
      expect(picks).toEqual([]);
      await load.click();

      await expect
        .poll(() => picks)
        .toEqual([{ type: 'PLA', color: '#ff0000' }]);
      expect(sent(stub, 'PUT')).toEqual([{ spool_id: 7, next_load: true }]);
      // The app holds its own load buttons while the choice is kept.
      expect(busy).toEqual([true, false]);
      expect(cancelled(stub)).toEqual([]);
    });

    // A spool made from a tag keeps the tag's colour, which may differ from
    // its material's. The printer is told the colour of the filament loaded.
    it('hands over the colour of the spool, not of its material', async () => {
      started({
        [TOOLS]: [printer([empty()])],
        [`${M}/materials/a/spools`]: [
          {
            status: 200,
            body: {
              spools: [spool(7, { color_rgba: '#00ff00ff' })],
              total: 1,
            },
          },
        ],
        [`${TOOLS}/0`]: [kept],
      });
      const { picks } = await mount();

      await page.getByRole('button', { name: /^PLA a/ }).click();
      await page.getByRole('combobox', { name: 'Spool', exact: true }).click();
      await page.getByRole('option', { name: /Spool #7/ }).click();
      await page.getByRole('button', { name: 'Load', exact: true }).click();

      await expect
        .poll(() => picks)
        .toEqual([{ type: 'PLA', color: '#00ff00' }]);
    });

    // A printer takes a filament name of seven characters at most.
    const silk = (extra: Record<string, unknown> = {}): Answer => ({
      status: 200,
      body: {
        rows: [{ ...row('b', 0), type: 'PLA-Silk', ...extra }, row('a', 2)],
        total: 2,
        stock_g: 800,
        stock_spools: 2,
      },
    });
    const asks = () =>
      page.getByText(
        "The printer gets no type name for this material, so it reads the spool's NFC tag or asks for the type on its screen.",
      );

    it('hands over the abbreviation of a material whose type the printer cannot take', async () => {
      started({
        [TOOLS]: [printer([empty()])],
        [`${M}/materials`]: [silk({ abbreviation: 'SILK' })],
        [`${TOOLS}/0`]: [kept],
      });
      const { picks } = await mount();

      await page.getByRole('button', { name: /^PLA b/ }).click();
      await expect
        .element(page.getByRole('button', { name: 'Load', exact: true }))
        .toBeEnabled();
      await expect.element(asks()).not.toBeInTheDocument();
      await page.getByRole('button', { name: 'Load', exact: true }).click();

      await expect
        .poll(() => picks)
        .toEqual([{ type: 'SILK', color: '#ff0000' }]);
    });

    // A spool has no abbreviation of its own, so its material's is handed over.
    it('hands over the abbreviation of the material of a picked spool', async () => {
      started({
        [TOOLS]: [printer([empty()])],
        [`${M}/materials`]: [
          {
            status: 200,
            body: {
              rows: [
                { ...row('a', 2), type: 'PLA-Silk', abbreviation: 'SILK' },
              ],
              total: 1,
              stock_g: 800,
              stock_spools: 2,
            },
          },
        ],
        [`${M}/materials/a/spools`]: [
          {
            status: 200,
            body: { spools: [spool(7, { type: 'PLA-Silk' })], total: 1 },
          },
        ],
        [`${TOOLS}/0`]: [kept],
      });
      const { picks } = await mount();

      await page.getByRole('button', { name: /^PLA a/ }).click();
      await page.getByRole('combobox', { name: 'Spool', exact: true }).click();
      await page.getByRole('option', { name: /Spool #7/ }).click();
      await expect.element(asks()).not.toBeInTheDocument();
      await page.getByRole('button', { name: 'Load', exact: true }).click();

      await expect
        .poll(() => picks)
        .toEqual([{ type: 'SILK', color: '#ff0000' }]);
    });

    it('says the printer will ask for the type when no name of the material fits', async () => {
      started({
        [TOOLS]: [printer([empty()])],
        [`${M}/materials`]: [silk()],
        [`${TOOLS}/0`]: [kept],
      });
      const { picks } = await mount();
      const load = page.getByRole('button', { name: 'Load', exact: true });

      await expect.element(asks()).not.toBeInTheDocument();
      await page.getByRole('button', { name: /^PLA b/ }).click();
      await expect.element(asks()).toBeVisible();
      await expect
        .element(load)
        .toHaveAccessibleDescription(/asks for the type/);
      await load.click();

      await expect.poll(() => picks).toEqual([{ type: '', color: '#ff0000' }]);

      // A material the printer takes by its type says nothing.
      await page.getByRole('button', { name: /^PLA a/ }).click();
      await expect.element(asks()).not.toBeInTheDocument();
    });

    // The app's menu says Change filament over a head that holds some.
    it('words its button after a change', async () => {
      started({ [TOOLS]: [printer([empty()])], [`${TOOLS}/0`]: [kept] });
      const { picks } = await mount({ action: 'change' });

      await page.getByRole('button', { name: /^PLA b/ }).click();
      await page.getByRole('button', { name: 'Change', exact: true }).click();

      await expect.poll(() => picks).toHaveLength(1);
    });

    it('keeps a material with no spool, on the MMU slot it was asked for', async () => {
      const stub = started({
        [TOOLS]: [
          printer([
            tool('0'),
            tool('0.0', { reported: reported() }),
            tool('0.1', { reported: reported({ abbreviation: '' }) }),
          ]),
        ],
        [`${TOOLS}/0.1`]: [kept],
      });
      const { picks } = await mount({ toolId: '0.1' });

      await page.getByRole('button', { name: /^PLA b/ }).click();
      await page.getByRole('button', { name: 'Load', exact: true }).click();

      await expect
        .poll(() => picks)
        .toEqual([{ type: 'PLA', color: '#ff0000' }]);
      expect(sent(stub, 'PUT')).toEqual([
        { material_uuid: 'b', next_load: true },
      ]);
    });

    // The app must not load a spool the module did not keep: the load would
    // end with nothing to assign.
    it('hands over nothing when the module refuses the choice', async () => {
      started({
        [TOOLS]: [printer([empty()])],
        [`${TOOLS}/0`]: [
          refused(409, 'materials/TOOL_REFUSED', {
            reason: 'busy',
            state: 'BUSY',
          }),
        ],
      });
      const { picks } = await mount();

      await page.getByRole('button', { name: /^PLA b/ }).click();
      await page.getByRole('button', { name: 'Load', exact: true }).click();

      await expect
        .element(
          page.getByText(
            'Not available while the printer is changing filament',
          ),
        )
        .toBeVisible();
      expect(picks).toEqual([]);
    });

    // The printer refused the load, or the app did not send it. The choice
    // would wait for the next busy period of the printer, which is somebody
    // else's load, so it is cancelled and the person is told. A printer that
    // refuses because it is busy has started that period already.
    it.each([
      ['refused', ''],
      ['unsent', ''],
      ['refused', 'l1'],
    ] as const)(
      'cancels the choice when the load is %s and the choice names the load %j',
      async (kind, loadId) => {
        const stub = started({
          [TOOLS]: [
            printer([empty()]),
            next({ state: 'waiting', load_id: loadId }),
          ],
          [`${TOOLS}/0`]: [kept],
        });
        await render(Toaster);
        const { picks } = await mount({ outcome: { kind } });

        await page.getByRole('button', { name: /^PLA b/ }).click();
        await page.getByRole('button', { name: 'Load', exact: true }).click();

        await expect
          .poll(() => cancelled(stub))
          .toEqual([`${TOOLS}/0/pending`]);
        expect(picks).toHaveLength(1);
        await expect
          .element(
            page.getByText(
              'The printer started no load, so Materials did not assign the selection.',
            ),
          )
          .toBeVisible();
      },
    );

    // Nobody saw how the load ended: the person left the printer's page, or
    // no answer arrived. The printer may still run it, and it may not have
    // turned busy yet, so the choice stays whether or not it names a load.
    // Nothing is said: the app has said that the outcome is unknown. A choice
    // whose load never starts is discarded after two minutes.
    it.each(['l1', ''])(
      'keeps the choice that names the load %j when nobody saw how the load ended',
      async (loadId) => {
        const stub = started({
          [TOOLS]: [
            printer([empty()]),
            next({ state: 'waiting', load_id: loadId }),
          ],
          [`${TOOLS}/0`]: [kept],
        });
        // A message of an earlier test may still be on the page, so the
        // call is watched and the page is not read.
        const said = vi.spyOn(toast, 'error');
        onTestFinished(() => {
          said.mockRestore();
        });
        const { picks } = await mount({
          outcome: { kind: 'refused', unknown: true },
        });

        await page.getByRole('button', { name: /^PLA b/ }).click();
        await page.getByRole('button', { name: 'Load', exact: true }).click();

        await expect.poll(() => picks).toHaveLength(1);
        // A cancel and a message would follow the pick at once.
        await new Promise((resolve) => setTimeout(resolve, 300));
        expect(cancelled(stub)).toEqual([]);
        expect(said).not.toHaveBeenCalled();
      },
    );

    // The menu shut before it sent the load, so a fault kept in the picker
    // would be shown to nobody. The choice still waits, and the person must
    // know that the next load takes it.
    it.each([
      [
        'the cancel fails',
        { [`${TOOLS}/0/pending`]: [refused(503, 'core.module/UNAVAILABLE')] },
        [`${TOOLS}/0/pending`],
      ],
      [
        'the tools cannot be read',
        {
          [TOOLS]: [
            printer([empty()]),
            refused(503, 'core.module/UNAVAILABLE'),
          ],
        },
        [],
      ],
    ])(
      'says that the choice still waits when the load is refused and %s',
      async (_name, routed, cancels) => {
        const stub = started({
          [TOOLS]: [printer([empty()]), next({ state: 'waiting' })],
          [`${TOOLS}/0`]: [kept],
          ...routed,
        });
        await render(Toaster);
        await mount({ outcome: { kind: 'refused' } });

        await page.getByRole('button', { name: /^PLA b/ }).click();
        await page.getByRole('button', { name: 'Load', exact: true }).click();

        await expect
          .element(
            page.getByText(
              'Materials could not cancel the selection. The next load that ends on this tool may take it.',
            ),
          )
          .toBeVisible();
        expect(cancelled(stub)).toEqual(cancels);
      },
    );

    // A load that ends refused may still have run: a person cancelled it at
    // the printer. The rules have read the tool, and their answer stays.
    it.each([
      ['a choice the rules assigned', { state: 'assigned', load_id: 'l1' }],
      [
        'a choice the rules discarded',
        { state: 'discarded', load_id: 'l1', reason: 'not-loaded' },
      ],
    ])('leaves %s when the load is refused', async (_name, pending) => {
      const stub = started({
        [TOOLS]: [printer([empty()]), next(pending)],
        [`${TOOLS}/0`]: [kept],
      });
      const { picks } = await mount({ outcome: { kind: 'refused' } });

      await page.getByRole('button', { name: /^PLA b/ }).click();
      await page.getByRole('button', { name: 'Load', exact: true }).click();

      await expect
        .poll(
          () =>
            stub.calls.filter(
              (c) => c.method === 'GET' && c.url.endsWith(TOOLS),
            ).length,
        )
        .toBe(2);
      expect(picks).toHaveLength(1);
      expect(cancelled(stub)).toEqual([]);
    });

    // The choice is kept with a request, and the app's menu may show another
    // head by the time it answers. The load would go to that head.
    it('sends no load for a choice kept after the menu moved on', async () => {
      const held = gate();
      const stub = started({
        [TOOLS]: [
          printer([empty(), tool('1', { reported: reported() })]),
          next({ state: 'waiting' }),
        ],
        [`${TOOLS}/0`]: [{ ...kept, held: held.held }],
      });
      const { picks, busy, moveTo } = await mount();

      await page.getByRole('button', { name: /^PLA b/ }).click();
      await page.getByRole('button', { name: 'Load', exact: true }).click();
      await expect.poll(() => sent(stub, 'PUT')).toHaveLength(1);
      await moveTo('1');
      held.open();

      await expect.poll(() => cancelled(stub)).toEqual([`${TOOLS}/0/pending`]);
      expect(picks).toEqual([]);
      expect(busy).toEqual([true]);
    });

    // A choice for a load that has not started names no load. It waits for
    // one, however long ago the last load finished, so the tools are not read
    // again and again for it.
    it('shows the choice waiting on the tile and reads the tools once', async () => {
      const stub = started({ [TOOLS]: [next({ state: 'waiting' })] });
      await draw(stub);

      await expect
        .element(page.getByText('Selected for this load: PLA b'))
        .toBeVisible();
      await new Promise((resolve) => setTimeout(resolve, 1300));
      expect(
        stub.calls.filter((c) => c.method === 'GET' && c.url.endsWith(TOOLS)),
      ).toHaveLength(1);
    });

    it('says the printer started no load', async () => {
      const stub = started({
        [TOOLS]: [next({ state: 'discarded', reason: 'not-started' })],
      });
      await draw(stub);

      await expect
        .element(
          page.getByText(
            'The printer started no load, so Materials did not assign the selection.',
          ),
        )
        .toBeVisible();
    });

    it('shuts the menu on Cancel', async () => {
      const stub = started({ [TOOLS]: [printer([empty()])] });
      const { closed } = await mount();

      await page.getByRole('button', { name: 'Cancel', exact: true }).click();

      expect(closed()).toBe(1);
      expect(sent(stub, 'PUT')).toEqual([]);
    });

    // The tools may answer before the core says whether the person may
    // change the stock. The list of types drawn for that moment would be
    // replaced by the spools under the cursor, and a click there would send a
    // load with no colour.
    it('draws nothing to click until the core says who may write', async () => {
      const access = gate();
      const stub = stubHost([{ status: 200, body: {} }], {
        mayOperateAfter: access.held,
        routed: {
          [TOOLS]: [printer([empty()])],
          [`${M}/materials`]: [{ status: 200, body: { rows: [], total: 0 } }],
        },
      });
      void setup(stub.host);
      await mount();

      await expect
        .poll(() => stub.calls.filter((c) => c.url.endsWith(TOOLS)).length)
        .toBe(1);
      await new Promise((resolve) => setTimeout(resolve, 100));
      await expect.element(types()).not.toBeInTheDocument();
      access.open();

      await expect
        .element(page.getByRole('button', { name: 'Load', exact: true }))
        .toBeVisible();
      await expect.element(types()).not.toBeInTheDocument();
    });

    // Where the module can keep no choice, the app's own list is drawn.
    it.each([
      ['a tool that reports no material', printer([tool('0')]), true],
      [
        'a printer that is printing',
        printer([empty({ assign: 'printing' })], { state: 'PRINTING' }),
        true,
      ],
      [
        'a paused print',
        printer([empty({ assign: 'printing' })], { state: 'PAUSED' }),
        true,
      ],
      [
        'a printer that is not connected',
        printer([empty()], { connected: false }),
        true,
      ],
      [
        'a person who may not operate the printer',
        printer([empty()], { may_operate: false }),
        true,
      ],
      ['a person who may not change the stock', printer([empty()]), false],
      ['a tool the printer does not have', printer([tool('1')]), true],
      [
        'a printer the module does not know',
        refused(404, 'materials/NOT_FOUND'),
        true,
      ],
      ['a read that failed', refused(503, 'core.module/UNAVAILABLE'), true],
    ])(
      'draws the list of filament types for %s',
      async (_name, answer, mayOperate) => {
        const stub = stubHost([{ status: 200, body: {} }], {
          mayOperate,
          routed: {
            [TOOLS]: [answer],
            [`${M}/materials`]: [{ status: 200, body: { rows: [], total: 0 } }],
          },
        });
        void setup(stub.host);
        await mount();

        await expect.element(types()).toBeVisible();
        await expect
          .element(page.getByRole('button', { name: 'Load', exact: true }))
          .not.toBeInTheDocument();
      },
    );
  });
});
