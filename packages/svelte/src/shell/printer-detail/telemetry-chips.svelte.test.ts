import { afterEach, describe, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { formatting } from '../../i18n';
import { expectNoViolations } from '../../test/axe';
import { fakeDevice } from '../../test/fakes';
import FilamentPickerProbe from '../../test/filament-picker-probe.svelte';
import { openSurface } from '../../test/open-surface';
import TelemetryChips from './telemetry-chips.svelte';
import type { TelemetrySource } from './types';

const silent: TelemetrySource = {
  value: () => undefined,
  points: () => [],
};

const device = {
  ...fakeDevice('printer-1', 'MK4S'),
  state: {
    '/tools/0/nozzle_temp': 234.6,
    '/tools/0/nozzle_target_temp': 235,
    '/temperature/bed': 59.8,
    '/temperature/bed_target': 60,
    '/tools/0/material_package_instance/package/material/abbreviation': 'PLA',
    '/speed': 100,
    '/flow': 95,
  },
};

/** The same printer, offering both heaters and in a state that takes them. */
const heating = {
  ...device,
  capabilities: [
    'core.command.set_nozzle_temperature',
    'core.command.set_bed_temperature',
  ],
  state: { ...device.state, '/state': 'IDLE' },
};

/** The same printer, offering both filament verbs and a type to load. */
const filament = {
  ...device,
  capabilities: [
    'core.command.load_filament',
    'core.command.load_filament#filament',
    'core.command.unload_filament',
  ],
  state: { ...device.state, '/state': 'IDLE' },
};

const nozzleChip = () =>
  page.getByRole('button', { name: /^Set extruder target, currently 235°C,/ });

const setButton = () => page.getByRole('button', { name: 'Set', exact: true });

afterEach(() => {
  formatting.temperature = 'celsius';
});

describe('TelemetryChips', () => {
  // One shape for every reading.
  it('draws every reading as one outlined chip', async () => {
    const { container } = await render(TelemetryChips, {
      props: { telemetry: silent, device },
    });

    const chips = [...container.querySelectorAll('[data-slot="badge"]')];
    expect(chips).toHaveLength(5);
    for (const chip of chips) {
      expect(chip.getAttribute('data-variant')).toBe('outline');
      expect(chip.className).toContain('font-mono');
      expect(chip.querySelector('svg')).not.toBeNull();
    }
  });

  // A tool changer is a printer whose tool tree holds more than one head,
  // whatever its model says (ADR-20261023-gna rule 12).
  it('names the active tool on a tool changer and nowhere else', async () => {
    const slotted = {
      ...device,
      state: {
        ...device.state,
        '/tools/1/active': true,
        '/tools/0/enabled': true,
        '/tools/1/enabled': true,
      },
    };
    const first = await render(TelemetryChips, {
      props: { telemetry: silent, device: slotted },
    });

    await expect.element(page.getByText('Tool 2')).toBeVisible();

    await first.unmount();
    await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: {
          ...device,
          state: {
            ...device.state,
            '/tools/0/active': true,
            '/tools/0/enabled': true,
          },
        },
      },
    });

    await expect.element(page.getByText('Tool 1')).not.toBeInTheDocument();
  });

  describe('on a tool changer', () => {
    const changer = {
      ...heating,
      capabilities: [
        ...heating.capabilities,
        'core.command.set_nozzle_temperature#tool',
      ],
      state: {
        ...heating.state,
        '/tools/1/active': true,
        '/tools/0/nozzle_temp': 185,
        '/tools/0/nozzle_target_temp': 0,
        '/tools/0/material_package_instance/package/material/abbreviation':
          'PLA',
        '/tools/1/nozzle_temp': 240,
        // The head printing now heats to 235, which the chip shows.
        '/tools/1/nozzle_target_temp': 235,
        '/tools/1/material_package_instance/package/material/abbreviation':
          'PETG',
      },
    };

    it('lists no head the printer switched off', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...changer,
            state: { ...changer.state, '/tools/2/enabled': false },
          },
          commands: { onCommand: vi.fn() },
        },
      });

      await nozzleChip().click();
      const surface = await openSurface();

      await expect
        .element(surface.getByRole('button', { name: /Tool 2 PETG Active/ }))
        .toBeVisible();
      await expect
        .element(surface.getByRole('button', { name: /Tool 3/ }))
        .not.toBeInTheDocument();
    });

    it('opens on the heads alone, the active one marked', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: changer,
          commands: { onCommand: vi.fn() },
        },
      });

      await nozzleChip().click();
      const surface = await openSurface();

      await expect
        .element(surface.getByRole('button', { name: /Tool 1 PLA/ }))
        .toBeVisible();
      await expect
        .element(surface.getByRole('button', { name: /Tool 2 PETG Active/ }))
        .toBeVisible();
      await expect.element(surface.getByRole('slider')).not.toBeInTheDocument();
    });

    it('heats the head picked from the list', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: changer,
          commands: { onCommand },
        },
      });

      await nozzleChip().click();
      await (
        await openSurface()
      )
        .getByRole('button', { name: /Tool 1 PLA/ })
        .click();
      const step = await openSurface();
      await expect
        .element(step.getByLabelText('Target for Tool 1 (°C)'))
        .toHaveValue(0);
      await step.getByRole('button', { name: 'PETG' }).click();
      await setButton().click();

      expect(onCommand).toHaveBeenCalledWith(
        'core.command.set_nozzle_temperature',
        { nozzle_temperature: '230', tool: '0' },
      );
    });

    // A head that reports its own target opens on it, not on zero.
    it('opens a head on the target it reports', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...changer,
            state: { ...changer.state, '/tools/0/nozzle_target_temp': 205 },
          },
          commands: { onCommand: vi.fn() },
        },
      });

      await nozzleChip().click();
      await (
        await openSurface()
      )
        .getByRole('button', { name: /Tool 1 PLA/ })
        .click();

      await expect
        .element((await openSurface()).getByLabelText('Target for Tool 1 (°C)'))
        .toHaveValue(205);
    });

    // Without the argument the verb heats only the active head.
    it('keeps the plain editor where the verb takes no tool', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: { ...changer, capabilities: heating.capabilities },
          commands: { onCommand: vi.fn() },
        },
      });

      await nozzleChip().click();
      const surface = await openSurface();

      await expect.element(surface.getByRole('slider')).toBeVisible();
    });
  });

  // The live stream is where a reader watches a number move.
  it('prefers the live reading over the record', async () => {
    await render(TelemetryChips, {
      props: {
        telemetry: {
          ...silent,
          value: (path) => (path === '/speed' ? 80 : undefined),
        },
        device,
      },
    });

    await expect.element(page.getByText('80%')).toBeVisible();
  });

  // A filament type is offered, and never a material from a catalogue.
  it('loads the filament type picked from the material chip', async () => {
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: { telemetry: silent, device: filament, commands: { onCommand } },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    await (await openSurface()).getByRole('button', { name: 'PETG' }).click();

    expect(onCommand).toHaveBeenCalledWith('core.command.load_filament', {
      filament: 'PETG',
    });
  });

  // The firmware reads the tag of the spool on the holder only for a load
  // that names no type, so the chip offers that load beside the types.
  it('loads with no type so the printer reads the spool tag', async () => {
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: { telemetry: silent, device: filament, commands: { onCommand } },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    await (
      await openSurface()
    )
      .getByRole('button', { name: 'Let the printer pick' })
      .click();

    expect(onCommand).toHaveBeenCalledWith(
      'core.command.load_filament',
      undefined,
    );
  });

  // A driver whose load verb takes no type loads whatever the printer asks
  // for, so a type picker there would promise what the printer ignores.
  it('offers a plain load where the verb declares no filament argument', async () => {
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: {
          ...filament,
          capabilities: [
            'core.command.load_filament',
            'core.command.unload_filament',
          ],
        },
        commands: { onCommand },
      },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    await expect
      .element(page.getByRole('button', { name: 'PETG' }))
      .not.toBeInTheDocument();
    await page.getByRole('button', { name: 'Load filament' }).click();

    expect(onCommand).toHaveBeenCalledWith(
      'core.command.load_filament',
      undefined,
    );
  });

  // With an MMU on, the firmware loads only the slot it is sent, so the
  // load names the slot picked. An unload takes no slot.
  it('loads the MMU slot picked from the material chip', async () => {
    const onCommand = vi.fn();
    const material = (abbreviation: string) => ({
      package: { material: { abbreviation } },
    });
    await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: {
          ...filament,
          capabilities: [
            ...filament.capabilities,
            'core.command.load_filament#slot',
          ],
          tools: {
            tool_count: 1,
            tools: {
              '0': { active: true, feeder: { slot_count: 3 } },
              '0.0': {
                active: true,
                material_package_instance: material('PLA'),
              },
              '0.1': null,
              '0.2': { active: false },
            },
          },
        },
        commands: { onCommand },
      },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    const surface = await openSurface();
    await expect
      .element(surface.getByRole('radio', { name: 'Slot 2' }))
      .not.toBeInTheDocument();
    await surface.getByRole('radio', { name: 'Slot 3' }).click();
    await surface.getByRole('button', { name: 'PETG' }).click();

    expect(onCommand).toHaveBeenCalledWith('core.command.load_filament', {
      filament: 'PETG',
      slot: '2',
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    await (
      await openSurface()
    )
      .getByRole('button', { name: 'Unload filament' })
      .click();

    expect(onCommand).toHaveBeenLastCalledWith(
      'core.command.unload_filament',
      undefined,
    );
  });

  // A tool changer loads and unloads the head picked, the active one first.
  it('loads and unloads the head picked on a tool changer', async () => {
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: {
          ...filament,
          capabilities: [
            ...filament.capabilities,
            'core.command.load_filament#tool',
            'core.command.unload_filament#tool',
          ],
          state: {
            ...filament.state,
            '/tools/1/active': true,
            '/tools/1/nozzle_temp': 30,
          },
        },
        commands: { onCommand },
      },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    const surface = await openSurface();
    await expect
      .element(surface.getByRole('radio', { name: 'Tool 2' }))
      .toBeChecked();
    await surface.getByRole('button', { name: 'Unload filament' }).click();

    expect(onCommand).toHaveBeenCalledWith('core.command.unload_filament', {
      tool: '1',
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    const again = await openSurface();
    await again.getByRole('radio', { name: 'Tool 1' }).click();
    await again.getByRole('button', { name: 'ASA' }).click();

    expect(onCommand).toHaveBeenLastCalledWith('core.command.load_filament', {
      filament: 'ASA',
      tool: '0',
    });
  });

  describe('on an MMU', () => {
    const material = (abbreviation: string) => ({
      package: { material: { abbreviation } },
    });
    // Three slots. The one in use is the third, unless a test says otherwise.
    const mmu = (id: string, active = '0.2') => ({
      ...filament,
      id,
      capabilities: [
        ...filament.capabilities,
        'core.command.load_filament#slot',
      ],
      tools: {
        tool_count: 1,
        tools: {
          '0': { active: true, feeder: { slot_count: 3 } },
          '0.0': {
            active: active === '0.0',
            material_package_instance: material('PLA'),
          },
          '0.1': { active: active === '0.1' },
          '0.2': { active: active === '0.2' },
        },
      },
    });
    const openFilament = async () => {
      await page
        .getByRole('button', { name: 'Material Load / unload' })
        .click();

      return openSurface();
    };

    // The toggle opens on the slot the printer feeds from, as the head
    // picker opens on the active head.
    it('loads the slot in use when no slot was picked', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: { telemetry: silent, device: mmu('a'), commands: { onCommand } },
      });

      const surface = await openFilament();
      await expect
        .element(surface.getByRole('radio', { name: 'Slot 3' }))
        .toBeChecked();
      await surface.getByRole('button', { name: 'PETG' }).click();

      expect(onCommand).toHaveBeenCalledWith('core.command.load_filament', {
        filament: 'PETG',
        slot: '2',
      });
    });

    // The page keeps this component when the reader moves to another
    // printer, so a pick made on one printer must not load the other.
    it('forgets the slot picked when the printer changes', async () => {
      const onCommand = vi.fn();
      const { rerender } = await render(TelemetryChips, {
        props: { telemetry: silent, device: mmu('a'), commands: { onCommand } },
      });

      await (
        await openFilament()
      )
        .getByRole('radio', { name: 'Slot 2' })
        .click();
      await userEvent.keyboard('{Escape}');

      await rerender({
        telemetry: silent,
        device: mmu('b', '0.0'),
        commands: { onCommand },
      });
      await (
        await openFilament()
      )
        .getByRole('button', { name: 'PETG' })
        .click();

      expect(onCommand).toHaveBeenCalledWith('core.command.load_filament', {
        filament: 'PETG',
        slot: '0',
      });
    });
  });

  // A load holds the printer until it finishes, which may wait for a person
  // at the printer. The store sends other verbs meanwhile, so the chip says
  // a load is running and holds the buttons of its own menu.
  it('says a load is running and sends nothing until it ends', async () => {
    const onCommand = vi.fn();
    const { rerender } = await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: filament,
        commands: { onCommand, pending: 'core.command.load_filament' },
      },
    });

    await page.getByRole('button', { name: /Loading filament/ }).click();
    const surface = await openSurface();
    await expect
      .element(surface.getByText(/The printer may be waiting for you/))
      .toBeVisible();
    const petg = surface.getByRole('button', { name: 'PETG' });
    await expect.element(petg).toBeDisabled();
    await petg.click({ force: true });
    await surface
      .getByRole('button', { name: 'Unload filament' })
      .click({ force: true });

    expect(onCommand).not.toHaveBeenCalled();

    // The printer refused the load, or it ended: the store lets go.
    await userEvent.keyboard('{Escape}');
    await rerender({
      telemetry: silent,
      device: filament,
      commands: { onCommand },
    });
    await (
      await (async () => {
        await page
          .getByRole('button', { name: 'Material Load / unload' })
          .click();

        return openSurface();
      })()
    )
      .getByRole('button', { name: 'PETG' })
      .click();

    expect(onCommand).toHaveBeenCalledOnce();
  });

  // Prusa Connect sends a load only to a printer that is not busy, and a
  // busy printer would run it as soon as it is free.
  it('holds a load while the printer is busy', async () => {
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: { ...filament, state: { ...filament.state, '/state': 'BUSY' } },
        commands: { onCommand },
      },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    const surface = await openSurface();
    await expect
      .element(surface.getByRole('button', { name: 'PETG' }))
      .toBeDisabled();
    await expect
      .element(surface.getByRole('button', { name: 'Unload filament' }))
      .toBeDisabled();
  });

  describe('with a change offered', () => {
    const MATERIAL = '/material_package_instance/package/material/abbreviation';
    const changer = {
      ...filament,
      capabilities: [
        ...filament.capabilities,
        'core.command.change_filament',
        'core.command.change_filament#filament',
      ],
    };
    const openFilament = async () => {
      await page
        .getByRole('button', { name: 'Material Load / unload' })
        .click();

      return openSurface();
    };

    // A load into a head that holds filament pushes the new filament into
    // the old. A change unloads it first.
    it('changes the filament of a head that holds some', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: { telemetry: silent, device: changer, commands: { onCommand } },
      });

      const surface = await openFilament();
      await expect
        .element(surface.getByText('Change filament', { exact: true }))
        .toBeVisible();
      await expect
        .element(surface.getByText('PLA is loaded.', { exact: false }))
        .toBeVisible();
      await surface.getByRole('button', { name: 'PETG' }).click();

      expect(onCommand).toHaveBeenCalledWith('core.command.change_filament', {
        filament: 'PETG',
      });

      await (
        await openFilament()
      )
        .getByRole('button', { name: 'Let the printer pick' })
        .click();

      expect(onCommand).toHaveBeenLastCalledWith(
        'core.command.change_filament',
        undefined,
      );

      await (
        await openFilament()
      )
        .getByRole('button', { name: 'Unload filament' })
        .click();

      expect(onCommand).toHaveBeenLastCalledWith(
        'core.command.unload_filament',
        undefined,
      );
    });

    it('loads an empty head', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...changer,
            state: { ...changer.state, [`/tools/0${MATERIAL}`]: '' },
          },
          commands: { onCommand },
        },
      });

      const surface = await openFilament();
      await expect
        .element(surface.getByText('Load filament', { exact: true }))
        .toBeVisible();
      await surface.getByRole('button', { name: 'PETG' }).click();

      expect(onCommand).toHaveBeenCalledWith('core.command.load_filament', {
        filament: 'PETG',
      });
    });

    // Each head of a tool changer is judged on its own filament.
    it('changes a loaded head and loads an empty one on a tool changer', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...changer,
            capabilities: [
              ...changer.capabilities,
              'core.command.load_filament#tool',
              'core.command.change_filament#tool',
              'core.command.unload_filament#tool',
            ],
            state: {
              ...changer.state,
              '/tools/1/active': true,
              [`/tools/1${MATERIAL}`]: 'PETG',
              [`/tools/0${MATERIAL}`]: '',
            },
          },
          commands: { onCommand },
        },
      });

      const surface = await openFilament();
      await expect
        .element(surface.getByRole('radio', { name: 'Tool 2' }))
        .toBeChecked();
      await surface.getByRole('button', { name: 'PLA' }).click();

      expect(onCommand).toHaveBeenCalledWith('core.command.change_filament', {
        filament: 'PLA',
        tool: '1',
      });

      const again = await openFilament();
      await again.getByRole('radio', { name: 'Tool 1' }).click();
      await again.getByRole('button', { name: 'ASA' }).click();

      expect(onCommand).toHaveBeenLastCalledWith('core.command.load_filament', {
        filament: 'ASA',
        tool: '0',
      });
    });

    // A change has no slot, so an MMU loads and unloads the slot picked.
    it('loads the slot on an MMU', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...changer,
            capabilities: [
              ...changer.capabilities,
              'core.command.load_filament#slot',
            ],
            tools: {
              tool_count: 1,
              tools: {
                '0': { active: true, feeder: { slot_count: 2 } },
                '0.0': {
                  active: true,
                  material_package_instance: {
                    package: { material: { abbreviation: 'PLA' } },
                  },
                },
                '0.1': { active: false },
              },
            },
          },
          commands: { onCommand },
        },
      });

      const surface = await openFilament();
      await expect
        .element(surface.getByText('Load filament', { exact: true }))
        .toBeVisible();
      await surface.getByRole('button', { name: 'PETG' }).click();

      expect(onCommand).toHaveBeenCalledWith('core.command.load_filament', {
        filament: 'PETG',
        slot: '0',
      });
    });

    it('says a change is running and sends nothing until it ends', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: changer,
          commands: { onCommand, pending: 'core.command.change_filament' },
        },
      });

      await page.getByRole('button', { name: /Changing filament/ }).click();
      const surface = await openSurface();
      const petg = surface.getByRole('button', { name: 'PETG' });
      await expect.element(petg).toBeDisabled();
      await petg.click({ force: true });
      await surface
        .getByRole('button', { name: 'Unload filament' })
        .click({ force: true });

      expect(onCommand).not.toHaveBeenCalled();
    });

    // The printer's change cannot resume a print, so a paused print unloads
    // and loads instead.
    it('holds a change on a paused print and keeps the unload', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...changer,
            state: { ...changer.state, '/state': 'PAUSED' },
          },
          commands: { onCommand: vi.fn() },
        },
      });

      const surface = await openFilament();
      await expect
        .element(surface.getByRole('button', { name: 'PETG' }))
        .toBeDisabled();
      await expect
        .element(surface.getByRole('button', { name: 'Unload filament' }))
        .toBeEnabled();
      // The types are greyed, so the text says why and promises no change.
      await expect
        .element(surface.getByText(/This works when the printer is/))
        .toBeVisible();
      expect(surface.getByText(/unloads it before/).elements()).toHaveLength(0);
    });
  });

  // An extension that knows spools draws its own picker in the popover. The
  // chip learns a type and a colour from it and nothing about the spool.
  describe('with a filament picker', () => {
    const MATERIAL = '/material_package_instance/package/material/abbreviation';
    const orange = { type: 'PETG', color: '#FF8000' };
    /** An empty head on a printer whose load and change take a colour. */
    const colored = {
      ...filament,
      capabilities: [
        ...filament.capabilities,
        'core.command.load_filament#color',
        'core.command.change_filament',
        'core.command.change_filament#filament',
        'core.command.change_filament#color',
      ],
      state: { ...filament.state, [`/tools/0${MATERIAL}`]: '' },
    };
    const openFilament = async () => {
      await page
        .getByRole('button', { name: 'Material Load / unload' })
        .click();

      return openSurface();
    };

    it('loads the type and the colour picked into an empty head', async () => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: colored,
          commands: { onCommand },
          pick: orange,
        },
      });

      const surface = await openFilament();
      await expect
        .element(surface.getByRole('button', { name: 'PETG' }))
        .not.toBeInTheDocument();
      const row = surface.getByRole('button', { name: 'Orange spool' });
      expect(row.element().getAttribute('data-tool')).toBe('0');
      expect(row.element().getAttribute('data-action')).toBe('load');
      await row.click();

      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.load_filament',
        { filament: 'PETG', color: '#FF8000' },
      );
      await expect.element(row).not.toBeInTheDocument();
    });

    it('changes a loaded head to the type and the colour picked', async () => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: {
            ...colored,
            state: { ...colored.state, [`/tools/0${MATERIAL}`]: 'PLA' },
          },
          commands: { onCommand },
          pick: orange,
        },
      });

      const row = (await openFilament()).getByRole('button', {
        name: 'Orange spool',
      });
      // The picker words its button after what the pick starts.
      expect(row.element().getAttribute('data-action')).toBe('change');
      await row.click();

      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.change_filament',
        { filament: 'PETG', color: '#FF8000' },
      );
    });

    // The printer refuses a load whose colour it cannot read, so a colour
    // goes out only as #RRGGBB and only where the verb takes one.
    it.each([
      ['a spool with no colour', colored, { type: 'PETG' }],
      ['a colour in another form', colored, { type: 'PETG', color: 'orange' }],
      ['a colour with opacity', colored, { type: 'PETG', color: '#FF800080' }],
      ['a verb that takes no colour', filament, orange],
    ])('sends no colour for %s', async (_name, printer, pick) => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: {
            ...printer,
            state: { ...printer.state, [`/tools/0${MATERIAL}`]: '' },
          },
          commands: { onCommand },
          pick,
        },
      });

      await (
        await openFilament()
      )
        .getByRole('button', { name: 'Orange spool' })
        .click();

      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.load_filament',
        { filament: 'PETG' },
      );
    });

    // A spool of a material with no type loads as the printer's own pick.
    it('names no type for a pick that has none', async () => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: colored,
          commands: { onCommand },
          pick: { type: '', color: '#FF8000' },
        },
      });

      await (
        await openFilament()
      )
        .getByRole('button', { name: 'Orange spool' })
        .click();

      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.load_filament',
        { color: '#FF8000' },
      );
    });

    it('names the MMU slot to the picker and loads the colour into it', async () => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: {
            ...colored,
            capabilities: [
              ...colored.capabilities,
              'core.command.load_filament#slot',
            ],
            tools: {
              tool_count: 1,
              tools: {
                '0': { active: true, feeder: { slot_count: 3 } },
                '0.0': { active: true },
                '0.1': { active: false },
                '0.2': { active: false },
              },
            },
          },
          commands: { onCommand },
          pick: orange,
        },
      });

      const surface = await openFilament();
      await surface.getByRole('radio', { name: 'Slot 3' }).click();
      const row = surface.getByRole('button', { name: 'Orange spool' });
      expect(row.element().getAttribute('data-tool')).toBe('0.2');
      await row.click();

      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.load_filament',
        { filament: 'PETG', color: '#FF8000', slot: '2' },
      );
    });

    /** Two empty heads, the second one in use. */
    const twoHeads = {
      ...colored,
      capabilities: [
        ...colored.capabilities,
        'core.command.load_filament#tool',
        'core.command.change_filament#tool',
        'core.command.unload_filament#tool',
      ],
      state: {
        ...colored.state,
        '/tools/1/active': true,
        [`/tools/1${MATERIAL}`]: '',
      },
    };

    it('names the head of a tool changer to the picker and loads into it', async () => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: twoHeads,
          commands: { onCommand },
          pick: orange,
        },
      });

      const surface = await openFilament();
      const row = surface.getByRole('button', { name: 'Orange spool' });
      expect(row.element().getAttribute('data-tool')).toBe('1');
      await surface.getByRole('radio', { name: 'Tool 1' }).click();
      expect(row.element().getAttribute('data-tool')).toBe('0');
      await row.click();

      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.load_filament',
        { filament: 'PETG', color: '#FF8000', tool: '0' },
      );
    });

    /** A write the test ends when it wants to. */
    const held = () => {
      let end = (): void => undefined;
      const write = new Promise<void>((resolve) => {
        end = resolve;
      });

      return { write, end };
    };

    // The picker keeps the choice with a request of its own before it hands
    // the pick over. A second load sent meanwhile would take the choice.
    it('holds its own buttons while the picker writes', async () => {
      const onCommand = vi.fn();
      const onoutcome = vi.fn();
      const { write, end } = held();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: twoHeads,
          commands: { onCommand },
          pick: orange,
          write,
          onoutcome,
        },
      });

      const surface = await openFilament();
      await surface.getByRole('button', { name: 'Orange spool' }).click();

      await expect
        .element(surface.getByRole('button', { name: 'Let the printer pick' }))
        .toBeDisabled();
      await expect
        .element(surface.getByRole('button', { name: 'Unload filament' }))
        .toBeDisabled();
      await expect
        .element(surface.getByRole('radio', { name: 'Tool 1' }))
        .toBeDisabled();
      expect(onCommand).not.toHaveBeenCalled();

      end();

      await vi.waitFor(() => {
        expect(onoutcome).toHaveBeenCalledExactlyOnceWith({ kind: 'accepted' });
      });
      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.load_filament',
        { filament: 'PETG', color: '#FF8000', tool: '1' },
      );
    });

    // The printer leaves standby during the write, and the list of types
    // takes the picker's place in the open menu. A picker that is gone never
    // says that its write ended, so its hold ends with it.
    it('ends the hold of a picker that left the open menu', async () => {
      const props = {
        telemetry: silent,
        device: twoHeads,
        commands: { onCommand: vi.fn() },
        pick: orange,
        write: held().write,
      };
      const { rerender } = await render(FilamentPickerProbe, { props });

      // The menu's heading changes with the printer's state, so the menu is
      // not found by it here.
      await openFilament();
      const spool = page.getByRole('button', { name: 'Orange spool' });
      const head = page.getByRole('radio', { name: 'Tool 1' });
      await spool.click();
      await expect.element(head).toBeDisabled();

      await rerender({
        ...props,
        device: {
          ...twoHeads,
          state: { ...twoHeads.state, '/state': 'BUSY' },
        },
      });
      await expect.element(spool).not.toBeInTheDocument();
      await expect.element(head).toBeEnabled();

      await rerender(props);
      await expect.element(spool).toBeVisible();
      await expect.element(head).toBeEnabled();
      await expect
        .element(page.getByRole('button', { name: 'Let the printer pick' }))
        .toBeEnabled();
    });

    // The pick belongs to the printer and the head the picker was drawn for.
    // The page keeps this component over a switch of printer, and a printer
    // changes its head on its own.
    it.each([
      [
        'the page shows another printer',
        { device: { ...twoHeads, id: 'printer-2' } },
      ],
      [
        'the printer takes another head',
        {
          device: {
            ...twoHeads,
            state: {
              ...twoHeads.state,
              '/tools/0/active': true,
              '/tools/1/active': false,
            },
          },
        },
      ],
      ['the menu is shut', undefined],
    ])('sends no pick that comes after %s', async (_name, change) => {
      const onCommand = vi.fn();
      const onoutcome = vi.fn();
      const { write, end } = held();
      const props = {
        telemetry: silent,
        device: twoHeads,
        commands: { onCommand },
        pick: orange,
        write,
        onoutcome,
      };
      const { rerender } = await render(FilamentPickerProbe, { props });

      await (
        await openFilament()
      )
        .getByRole('button', { name: 'Orange spool' })
        .click();
      if (change === undefined) await userEvent.keyboard('{Escape}');
      else await rerender({ ...props, ...change });
      end();

      await vi.waitFor(() => {
        expect(onoutcome).toHaveBeenCalledExactlyOnceWith({ kind: 'unsent' });
      });
      expect(onCommand).not.toHaveBeenCalled();
    });

    // What became of the load goes back to the picker, which cancels the
    // choice it kept when the printer refused.
    it('answers the picker what became of the load', async () => {
      const refused = { kind: 'refused', fault: { code: 'PRINTER_BUSY' } };
      const onoutcome = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: colored,
          commands: { onCommand: vi.fn().mockResolvedValue(refused) },
          pick: orange,
          onoutcome,
        },
      });

      await (
        await openFilament()
      )
        .getByRole('button', { name: 'Orange spool' })
        .click();

      await vi.waitFor(() => {
        expect(onoutcome).toHaveBeenCalledExactlyOnceWith(refused);
      });
    });

    it('lets the picker shut the popover and send nothing', async () => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: colored,
          commands: { onCommand },
          pick: orange,
        },
      });

      const close = (await openFilament()).getByRole('button', {
        name: 'Close the picker',
      });
      await close.click();

      await expect.element(close).not.toBeInTheDocument();
      expect(onCommand).not.toHaveBeenCalled();
    });

    // The extension has nothing for this head, so it draws the list of types
    // it was handed, and a type alone carries no colour.
    it('keeps the list of types for a picker with nothing to offer', async () => {
      const onCommand = vi.fn();
      await render(FilamentPickerProbe, {
        props: { telemetry: silent, device: colored, commands: { onCommand } },
      });

      await (
        await openFilament()
      )
        .getByRole('button', { name: 'PETG' })
        .click();

      expect(onCommand).toHaveBeenCalledExactlyOnceWith(
        'core.command.load_filament',
        { filament: 'PETG' },
      );
    });

    // The store sends other verbs while the printer runs a load, so the chip
    // itself keeps the picker away until the load ends.
    it('draws no picker while the printer runs a load', async () => {
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: colored,
          commands: {
            onCommand: vi.fn(),
            pending: 'core.command.load_filament',
          },
          pick: orange,
        },
      });

      await page.getByRole('button', { name: /Loading filament/ }).click();
      const surface = await openSurface();
      await expect
        .element(surface.getByRole('button', { name: 'PETG' }))
        .toBeDisabled();
      await expect
        .element(surface.getByRole('button', { name: 'Orange spool' }))
        .not.toBeInTheDocument();
    });

    // A pick is sent at once, so no picker is drawn where nothing can be
    // sent, and none where the verb takes no type to send.
    it.each([
      [
        'a busy printer',
        { ...colored, state: { ...colored.state, '/state': 'BUSY' } },
      ],
      [
        'a verb that takes no type',
        {
          ...colored,
          capabilities: [
            'core.command.load_filament',
            'core.command.load_filament#color',
          ],
        },
      ],
    ])('draws no picker for %s', async (_name, printer) => {
      await render(FilamentPickerProbe, {
        props: {
          telemetry: silent,
          device: printer,
          commands: { onCommand: vi.fn() },
          pick: orange,
        },
      });

      const surface = await openFilament();
      await expect
        .element(
          surface.getByRole('button', { name: /Load filament|PETG/ }).first(),
        )
        .toBeVisible();
      await expect
        .element(surface.getByRole('button', { name: 'Orange spool' }))
        .not.toBeInTheDocument();
    });
  });

  it('unloads the filament from the material chip', async () => {
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: { telemetry: silent, device: filament, commands: { onCommand } },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    await page.getByRole('button', { name: 'Unload filament' }).click();

    expect(onCommand).toHaveBeenCalledWith(
      'core.command.unload_filament',
      undefined,
    );
  });

  // The chevron is a promise that the chip opens something.
  it('leaves the heaters as readings without a port', async () => {
    const { container } = await render(TelemetryChips, {
      props: { telemetry: silent, device: heating },
    });

    expect(container.querySelectorAll('button')).toHaveLength(0);
  });

  // A verb the printer never offered is absence of a feature.
  it('draws a heater the printer never offered as a reading', async () => {
    const { container } = await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: {
          ...heating,
          capabilities: ['core.command.set_bed_temperature'],
        },
        commands: { onCommand: vi.fn() },
      },
    });

    await expect
      .element(
        page.getByRole('button', { name: /^Set bed target, currently 60°C,/ }),
      )
      .toBeInTheDocument();
    expect(container.querySelectorAll('button')).toHaveLength(1);
  });

  // The same table the Controls tab offers.
  it("sets a heater from the printer's own preheat table", async () => {
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: { telemetry: silent, device: heating, commands: { onCommand } },
    });

    await nozzleChip().click();
    await (await openSurface()).getByRole('button', { name: 'PETG' }).click();
    await (
      await openSurface()
    )
      .getByRole('button', { name: 'Set', exact: true })
      .click();

    expect(onCommand).toHaveBeenCalledWith(
      'core.command.set_nozzle_temperature',
      { nozzle_temperature: '230' },
    );
  });

  // The chip reads in the unit the reader chose, so the editor behind it
  // must too, and the printer is still sent Celsius.
  it('edits a heater in Fahrenheit when the reader chose it', async () => {
    formatting.temperature = 'fahrenheit';
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: { telemetry: silent, device: heating, commands: { onCommand } },
    });

    await page
      .getByRole('button', { name: /^Set extruder target, currently 455°F,/ })
      .click();
    await expect
      .element(page.getByRole('spinbutton', { name: 'Target (°F)' }))
      .toHaveValue(455);
    await (await openSurface()).getByRole('button', { name: 'PETG' }).click();
    await (
      await openSurface()
    )
      .getByRole('button', { name: 'Set', exact: true })
      .click();

    expect(onCommand).toHaveBeenCalledWith(
      'core.command.set_nozzle_temperature',
      { nozzle_temperature: '230' },
    );
  });

  // One step of the slider is nine Fahrenheit, which is five Celsius. With a
  // one-degree step, the step above 32 °F would be sent as 1 °C.
  it('moves a Fahrenheit editor by a whole Celsius step', async () => {
    formatting.temperature = 'fahrenheit';
    const onCommand = vi.fn();
    await render(TelemetryChips, {
      props: { telemetry: silent, device: heating, commands: { onCommand } },
    });

    await page
      .getByRole('button', { name: /^Set extruder target, currently 455°F,/ })
      .click();
    const surface = await openSurface();
    await surface.getByRole('slider').click();
    await userEvent.keyboard('{Home}');
    await userEvent.keyboard('{ArrowRight}');
    await surface.getByRole('button', { name: 'Set', exact: true }).click();

    expect(onCommand).toHaveBeenCalledWith(
      'core.command.set_nozzle_temperature',
      { nozzle_temperature: '5' },
    );
  });

  it("opens on the printer's own refusal", async () => {
    await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: heating,
        commands: { onCommand: vi.fn(), locked: true },
      },
    });

    await nozzleChip().click();

    await expect
      .element(page.getByText('This printer is locked.'))
      .toBeVisible();
    await expect.element(setButton()).not.toBeInTheDocument();
  });

  // Nobody here lifts a refusal of the server below that holds the printer,
  // so the chips stay shut, and a pointer, a keyboard and a screen reader
  // all reach why. A refusal of this server opens the chip to say why.
  describe('refused to the person who asks', () => {
    const REMOTE =
      'Server zabovresky does not allow control from the servers above.';
    const remote = {
      source: { module: 'fractal', path: ['brno', 'zabovresky'] },
    };
    const bedChip = () =>
      page.getByRole('button', { name: /^Set bed target, currently 60°C/ });
    const materialChip = () =>
      page.getByRole('button', { name: 'Material Load / unload' });

    it('shuts the heaters of a printer whose server refuses control from above', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...heating,
            ...remote,
            state: { ...heating.state, '/remote/control': false },
          },
          commands: { onCommand },
        },
      });

      for (const chip of [nozzleChip(), bedChip()]) {
        await expect.element(chip).toHaveAttribute('aria-disabled', 'true');
        await expect.element(chip).toHaveAttribute('title', REMOTE);
        await expect.element(chip).toHaveAccessibleDescription(REMOTE);
      }
      await nozzleChip().click({ force: true });
      expect(
        document.querySelector('[data-slot="popover-content"]'),
      ).toBeNull();
    });

    it('shuts the filament menu of a printer whose server refuses control from above', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...filament,
            ...remote,
            state: { ...filament.state, '/remote/control': false },
          },
          commands: { onCommand: vi.fn() },
        },
      });

      await expect
        .element(materialChip())
        .toHaveAttribute('aria-disabled', 'true');
      await expect.element(materialChip()).toHaveAttribute('title', REMOTE);
      await expect.element(materialChip()).toHaveAccessibleDescription(REMOTE);
      await materialChip().click({ force: true });
      expect(document.querySelector('[data-part="filament-menu"]')).toBeNull();
    });

    it('opens the heaters of a person who may not operate the printer, to say why', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: { ...heating, verbs: [], actions: ['observe'] },
          commands: { onCommand: vi.fn() },
        },
      });

      await expect.element(nozzleChip()).toBeEnabled();
      await expect
        .element(nozzleChip())
        .not.toHaveAttribute('aria-disabled', 'true');
      await nozzleChip().click();
      await expect
        .element(
          page.getByText('You are not allowed to do this on this printer.'),
        )
        .toBeVisible();
    });

    // The server below lets the servers above in: the chips work as they
    // do on a printer of this server.
    it('opens the heaters of a printer whose server allows control', async () => {
      await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...heating,
            ...remote,
            state: { ...heating.state, '/remote/control': true },
          },
          commands: { onCommand: vi.fn() },
        },
      });

      await expect.element(nozzleChip()).toBeEnabled();
      await expect.element(bedChip()).toBeEnabled();
    });
  });

  describe('the chamber', () => {
    const coreOne = {
      ...heating,
      model: 'CoreOne',
      capabilities: [
        ...heating.capabilities,
        'core.command.set_chamber_target_temp',
        'core.command.set_chamber_target_temp#chamber.target_temp',
      ],
      state: {
        ...heating.state,
        '/temperature/chamber': 38.4,
        '/temperature/chamber_target': 45,
      },
    };

    // A printer with no chamber has neither the reading nor the verb.
    it('draws no chamber chip on a printer without one', async () => {
      await render(TelemetryChips, {
        props: { telemetry: silent, device: heating },
      });

      await expect
        .element(page.getByText('Chamber', { exact: true }))
        .not.toBeInTheDocument();
    });

    it('sets the chamber target on a CORE One', async () => {
      const onCommand = vi.fn();
      await render(TelemetryChips, {
        props: { telemetry: silent, device: coreOne, commands: { onCommand } },
      });

      await page
        .getByRole('button', {
          name: /^Set chamber target, currently 45°C,/,
        })
        .click();
      const surface = await openSurface();
      await surface.getByRole('spinbutton', { name: 'Target (°C)' }).fill('50');
      await surface.getByRole('button', { name: 'Set', exact: true }).click();

      expect(onCommand).toHaveBeenCalledWith(
        'core.command.set_chamber_target_temp',
        { 'chamber.target_temp': '50' },
      );
    });

    // An XL reports the air of its enclosure and takes no chamber target.
    it('draws an enclosure reading with no verb as a reading', async () => {
      const { container } = await render(TelemetryChips, {
        props: {
          telemetry: silent,
          device: {
            ...heating,
            state: { ...heating.state, '/temperature/chamber': 31 },
          },
          commands: { onCommand: vi.fn() },
        },
      });

      expect(container.textContent).toContain('31°');
      expect(container.querySelectorAll('button')).toHaveLength(2);
    });
  });

  it('has nothing axe objects to', async () => {
    const { container } = await render(TelemetryChips, {
      props: { telemetry: silent, device },
    });

    await expectNoViolations(container);
  });

  it('has nothing axe objects to once the heaters are controls', async () => {
    const { container } = await render(TelemetryChips, {
      props: {
        telemetry: silent,
        device: heating,
        commands: { onCommand: vi.fn() },
      },
    });

    await expectNoViolations(container);
  });
});
