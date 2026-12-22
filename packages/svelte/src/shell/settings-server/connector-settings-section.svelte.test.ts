import { describe, expect, it } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { ConnectorSettings } from '../../data';
import type { ConnectorSettingsClient, ConnectorSettingsRow } from '../../data';
import { expectNoViolations } from '../../test/axe';
import ConnectorSettingsSection from './connector-settings-section.svelte';

/** A Formlabs connector whose Dashboard client is in config.yaml. */
const formlabs = (
  stored: Record<string, unknown>,
  restartNeeded = false,
): ConnectorSettingsRow => ({
  name: 'formlabs',
  type: 'formlabs',
  summary: 'A Formlabs resin printer.',
  restart_needed: restartNeeded,
  settings: [
    {
      key: 'dashboard_client_id',
      type: 'string',
      required: false,
      summary: 'The client id of a Dashboard API client.',
      secret: false,
      source: 'file',
      value: 'GoWjExampleClientId0123456789abcd',
    },
    {
      key: 'website_api',
      type: 'bool',
      required: false,
      default: 'false',
      summary: 'Also read the website API.',
      secret: false,
      ...('website_api' in stored
        ? { source: 'stored' as const, value: stored.website_api }
        : {}),
    },
    {
      key: 'website_password',
      type: 'secret',
      required: false,
      summary: 'The password of that login.',
      secret: true,
      ...('website_password' in stored
        ? { source: 'stored' as const, value: 'xxxxx' }
        : {}),
    },
  ],
});

interface Server {
  stored: Record<string, unknown>;
  written: Record<string, unknown>[];
}

/** The real store over a fake client, so the section is tested with what ships. */
const storeOver = (
  stored: Record<string, unknown> = {},
): { store: ConnectorSettings; server: Server } => {
  const server: Server = { stored, written: [] };
  const client: ConnectorSettingsClient = {
    listConnectorSettings: () =>
      Promise.resolve({
        items: [formlabs(server.stored, server.written.length > 0)],
        version: String(server.written.length),
      }),
    putConnectorSettings: (request) => {
      server.written.push(request.body.settings);
      server.stored = request.body.settings;

      return Promise.resolve({
        items: [formlabs(server.stored, true)],
        version: String(server.written.length),
      });
    },
  };

  return { store: new ConnectorSettings(client), server };
};

/** The store's fields as a plain source, so a test can hand in other rows. */
const storeFields = (store: ConnectorSettings) => ({
  rows: store.rows,
  loaded: store.loaded,
  loadError: store.loadError,
  saving: store.saving,
  faultFor: store.faultFor,
  fault: store.fault,
  conflict: store.conflict,
  save: (name: string, settings: Record<string, unknown>) =>
    store.save(name, settings),
  load: () => store.load(),
});

describe('ConnectorSettingsSection', () => {
  it('shows a setting config.yaml sets, and offers no field for it', async () => {
    const { store } = storeOver();
    await store.load();
    await render(ConnectorSettingsSection, { props: { source: store } });

    await expect.element(page.getByText('GoWj…')).toBeVisible();
    expect(document.body.textContent).not.toContain('ExampleClientId');
    expect(
      page.getByRole('textbox', { name: /Dashboard client id/i }).elements(),
    ).toHaveLength(0);
  });

  it('shows a short value from config.yaml whole', async () => {
    const { store } = storeOver();
    await store.load();
    const row = formlabs({});
    const short = {
      ...row,
      settings: (row.settings ?? []).map((setting) =>
        setting.source === 'file' ? { ...setting, value: 'an-id' } : setting,
      ),
    };
    await render(ConnectorSettingsSection, {
      props: { source: { ...storeFields(store), rows: [short] } },
    });

    await expect
      .element(page.getByText('an-id', { exact: true }))
      .toBeVisible();
  });

  it('stores a switch and says a restart is needed', async () => {
    const { store, server } = storeOver();
    await store.load();
    await render(ConnectorSettingsSection, { props: { source: store } });

    await userEvent.click(page.getByRole('switch', { name: /Website api/i }));
    await userEvent.click(page.getByRole('button', { name: /save/i }));

    await expect.element(page.getByText(/next restart/i)).toBeVisible();
    expect(server.written.at(-1)).toMatchObject({ website_api: true });
  });

  it('keeps a stored password it never shows', async () => {
    const { store, server } = storeOver({
      website_api: true,
      website_password: 'kept',
    });
    await store.load();
    await render(ConnectorSettingsSection, { props: { source: store } });

    await userEvent.click(page.getByRole('switch', { name: /Website api/i }));
    await userEvent.click(page.getByRole('button', { name: /save/i }));

    await expect.poll(() => server.written.length).toBe(1);
    expect(server.written[0]).toMatchObject({ website_password: 'xxxxx' });
  });

  it('has no accessibility violations', async () => {
    const { store } = storeOver({ website_api: true });
    await store.load();
    const { container } = await render(ConnectorSettingsSection, {
      props: { source: store },
    });

    await expectNoViolations(container);
  });
});
