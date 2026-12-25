import { beforeEach, describe, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { appContext } from '../../test/app-context';
import { device, page as pageOf } from '../../test/devices';
import {
  acceptedLinkOf,
  fractalAnswers,
  linkOf,
  MOUNT,
  nodeOf,
  setupLinkOf,
} from '../../test/fractal-samples';
import { type Handler, json, problem, type Routes } from '../../test/stub';
import { NetworkPage, NetworkView } from '../fractal/network';
import Fractal from './fractal.svelte';

const NO_LINK: Routes = {
  ...fractalAnswers(),
  'GET /api/v1/links': json(200, { items: [] }),
};

const EMPTY = 'Connect your servers';

const drawPage = async (
  routes: Routes,
  over: Partial<Parameters<typeof render<typeof NetworkPage>>[1]> = {},
) => {
  const ctx = appContext(routes);
  await Promise.all([ctx.link.load(), ctx.link.readAccess()]);
  await render(NetworkPage, {
    props: {
      link: ctx.link,
      nodes: ctx.fractalNetwork,
      interfaces: ctx.fractalInterfaces,
      view: new NetworkView(),
      devices: undefined,
      printersHref: () => '/printers',
      ...over,
    },
  });
};

describe('the Fractal page', () => {
  // Wide enough for the panel beside the tree.
  beforeEach(async () => {
    await page.viewport(1280, 900);
  });

  it('shows the counts of the network, its servers and this server', async () => {
    await render(Fractal, { props: { ctx: appContext(fractalAnswers()) } });

    await expect
      .element(page.getByRole('treeitem', { name: /^lab/ }))
      .toMatchTextContent(/2 servers · 3 printers/);
    // ADR-20261222-ayn rule 12.
    await expect.element(page.getByText('2 connections lost')).toBeVisible();
    await expect
      .element(page.getByRole('region', { name: 'Details of brno' }))
      .toBeVisible();

    await page.getByRole('treeitem', { name: /^workshop/ }).click();
    await expect
      .element(page.getByRole('region', { name: 'Details of workshop' }))
      .toBeVisible();
  });

  // Rule 3.
  it.each([
    ['Let servers connect', '/fractal/accept'],
    ['Connect to a server', '/fractal/join'],
  ])('starts "%s" on a server with no link', async (action, path) => {
    const go = vi.fn();
    await render(Fractal, { props: { ctx: appContext(NO_LINK, { go }) } });

    await page.getByRole('button', { name: action }).click();

    expect(go).toHaveBeenCalledExactlyOnceWith(path);
  });

  it('offers the two actions again on a server that left', async () => {
    const ctx = appContext(fractalAnswers({ link: setupLinkOf() }));
    await render(Fractal, { props: { ctx } });

    await expect.element(page.getByText('Connect your servers')).toBeVisible();
  });

  // Rule 20.
  it('disconnects, connects and accepts from the panel of this server', async () => {
    const link = linkOf({ accepting: false, nodes: [] });
    const ctx = appContext({
      ...fractalAnswers({ link }),
      'POST /api/v1/links/fractal/leave': json(200, setupLinkOf()),
    });
    await render(Fractal, { props: { ctx } });
    for (const name of ['Connect to a server', 'Let servers connect']) {
      await expect.element(page.getByRole('button', { name })).toBeVisible();
    }
    await page
      .getByRole('button', { name: 'Disconnect from the server above' })
      .click();

    await expect
      .element(page.getByRole('button', { name: 'Disconnect', exact: true }))
      .toBeEnabled();
  });

  // Rule 20.
  it('changes what the server above may do from the panel of this server', async () => {
    const link = setupLinkOf(
      { step: 'connected', parent_access: 'all' },
      { uplink: { state: 'connected' } },
    );
    const ctx = appContext(fractalAnswers({ link }));
    await render(Fractal, { props: { ctx } });
    await page.getByRole('button', { name: /^Change what .* may do$/ }).click();

    await expect
      .element(
        page.getByRole('radio', { name: 'See and control all printers' }),
      )
      .toBeChecked();
    await page.getByRole('button', { name: 'Cancel' }).click();
    await expect.element(page.getByRole('alertdialog')).not.toBeInTheDocument();
  });

  it('changes no access from above on a server that is under none', async () => {
    const link = acceptedLinkOf();
    const ctx = appContext(
      fractalAnswers({ link: { ...link, nodes: [nodeOf('lab')] } }),
    );
    await render(Fractal, { props: { ctx } });
    await expect
      .element(page.getByRole('button', { name: 'Connect to a server' }))
      .toBeVisible();

    await expect
      .element(page.getByRole('button', { name: /^Change what .* may do$/ }))
      .not.toBeInTheDocument();
  });

  it('offers no action to a person who may not configure the link', async () => {
    const ctx = appContext(fractalAnswers({ allowed: false }));
    await render(Fractal, { props: { ctx } });
    await expect
      .element(page.getByRole('region', { name: 'Details of brno' }))
      .toBeVisible();

    await expect
      .element(
        page.getByRole('button', {
          name: /server above|servers connect|to a server|from above/,
        }),
      )
      .not.toBeInTheDocument();
  });

  // The core lets only an organization administrator run the wizard.
  it.each([
    ['with a network', fractalAnswers(), 'Details of brno'],
    ['with no link', NO_LINK, undefined],
  ])(
    'offers no action to a manager of links alone, %s',
    async (_, answers, panel) => {
      const ctx = appContext({
        ...answers,
        'GET /api/v1/links/fractal': json(
          200,
          setupLinkOf({ may_configure: false }),
        ),
      });
      await render(Fractal, { props: { ctx } });
      await expect
        .element(
          panel === undefined
            ? page.getByText(EMPTY)
            : page.getByRole('region', { name: panel }),
        )
        .toBeVisible();
      await expect.poll(() => ctx.link.accessRead).toBe(true);

      expect(ctx.link.access.configure).toBe(true);
      await expect
        .element(
          page.getByRole('button', {
            name: /server above|servers? connect|to a server/i,
          }),
        )
        .not.toBeInTheDocument();
    },
  );

  // Rule 2.
  it('says so to a person who may neither configure nor see a link', async () => {
    const ctx = appContext({
      ...NO_LINK,
      'POST /api/v1/access/check': json(200, { allowed: false }),
    });
    await render(Fractal, { props: { ctx } });

    await expect
      .element(page.getByText('You may not see the Fractal network'))
      .toBeVisible();
  });

  it('shows a failed read and reads again when asked', async () => {
    let broken = true;
    const answers = fractalAnswers();
    const ctx = appContext({
      ...answers,
      'GET /api/v1/links': () =>
        broken
          ? problem(500, 'core.api/INTERNAL')
          : json(200, { items: [linkOf()] }),
    });
    await render(Fractal, { props: { ctx } });
    await expect.element(page.getByRole('alert')).toBeVisible();

    broken = false;
    await page.getByRole('button', { name: 'Try again' }).click();

    await expect
      .element(page.getByRole('treeitem', { name: /^lab/ }))
      .toBeVisible();
  });

  it('keeps its own connections on screen when the list further below fails', async () => {
    const ctx = appContext({
      ...fractalAnswers(),
      [`GET ${MOUNT}/nodes`]: problem(503, 'module/DOWN'),
    });
    await render(Fractal, { props: { ctx } });

    await expect
      .element(page.getByText(/could not read the servers further below/))
      .toBeVisible();
    await expect
      .element(page.getByRole('treeitem', { name: /^workshop/ }))
      .toBeVisible();
  });

  it('says that the network is switched off', async () => {
    const link = linkOf({ enabled: false, running: false, nodes: [] });
    const ctx = appContext(fractalAnswers({ link }));
    await render(Fractal, { props: { ctx } });

    await expect
      .element(page.getByText(/is switched off on this server/))
      .toBeVisible();
    expect(ctx.fractalNetwork.nodes).toBeUndefined();
  });

  // Rule 30. The first is the file an older release shipped, whose link has
  // another type and so no procedure.
  it.each([
    ['of an older release', undefined],
    ['with the block of today', setupLinkOf().procedure],
  ])('tells an administrator what to do in a file %s', async (_, procedure) => {
    const link = linkOf({
      enabled: false,
      running: false,
      nodes: [],
      declared_in_file: '/srv/config.yaml',
    });
    if (procedure !== undefined) link.procedure = procedure;
    delete link.uplink;
    await render(Fractal, {
      props: { ctx: appContext(fractalAnswers({ link })) },
    });

    await expect.element(page.getByText('/srv/config.yaml')).toBeVisible();
    await expect
      .element(page.getByText('resources.link.fractal'))
      .toBeVisible();
    await expect
      .element(page.getByText(/Remove the block below from the file/))
      .toBeVisible();
    for (const name of ['Connect to a server', 'Let servers connect']) {
      await expect
        .element(page.getByRole('button', { name }))
        .not.toBeInTheDocument();
    }
  });

  it('tells an administrator to edit the file of a link that runs', async () => {
    const link = linkOf({ declared_in_file: '/srv/config.yaml' });
    await render(Fractal, {
      props: { ctx: appContext(fractalAnswers({ link })) },
    });

    await expect
      .element(page.getByText(/edit the block below and restart this server/))
      .toBeVisible();
    await expect
      .element(page.getByRole('button', { name: /^Disconnect/ }))
      .not.toBeInTheDocument();
  });

  // The link lists no printer while it is switched off.
  it('counts the printers of this server the same everywhere', async () => {
    const link = linkOf({ enabled: false, running: false, nodes: [] });
    const own = ['one', 'two', 'three', 'four'].map((id) => device({ id }));
    const ctx = appContext({
      ...fractalAnswers({ link }),
      'GET /api/v1/devices': json(200, pageOf(own)),
    });
    void ctx.fleet.load();
    await render(Fractal, { props: { ctx } });

    await expect
      .element(page.getByRole('treeitem', { name: /^brno/ }))
      .toMatchTextContent(/4 printers/);
    await expect
      .element(page.getByText('No server below this one · 4 printers'))
      .toBeVisible();
    await expect
      .element(page.getByRole('region', { name: 'Details of brno' }))
      .toMatchTextContent(/Printers\s*4/);
  });

  // The top server joins none, so only the address it set up tells that it is
  // in a network while its link does not run.
  it.each([
    [{ enabled: false, running: false }, /is switched off on this server/],
    [{ enabled: true, running: false }, /is not running on this server/],
  ])('shows a set up top server with %o', async (state, notice) => {
    const link = setupLinkOf({ address: 'hq.example.com' }, state);
    delete link.uplink;
    const ctx = appContext(fractalAnswers({ link }));
    await render(Fractal, { props: { ctx } });

    await expect.element(page.getByText(notice)).toBeVisible();
    await expect.element(page.getByText(EMPTY)).not.toBeInTheDocument();
  });

  it('shows no server further below once the network is switched off', async () => {
    let link = linkOf();
    const ctx = appContext({
      ...fractalAnswers(),
      'GET /api/v1/links': () => json(200, { items: [link] }),
    });
    await render(Fractal, { props: { ctx } });
    await expect
      .element(page.getByRole('treeitem', { name: /^lab/ }))
      .toMatchTextContent(/2 servers/);

    link = linkOf({ enabled: false, running: false, nodes: [] });
    await ctx.link.load();

    await expect
      .element(page.getByText(/is switched off on this server/))
      .toBeVisible();
    await expect
      .element(page.getByRole('treeitem', { name: /^lab/ }))
      .not.toBeInTheDocument();
  });

  it('shows a refusal on the server it is about, and only until it was read', async () => {
    let refuse: () => void = () => undefined;
    const ctx = appContext({
      ...fractalAnswers(),
      'POST /api/v1/links/fractal/nodes/zlin/reject': () =>
        new Promise((resolve) => {
          refuse = () => {
            resolve(problem(409, 'core.link/NOT_WAITING'));
          };
        }),
    });
    await render(Fractal, { props: { ctx } });
    const open = async (name: string) => {
      await page
        .getByRole('treeitem', { name: new RegExp(`^${name}`) })
        .click();
      await expect
        .element(page.getByRole('region', { name: `Details of ${name}` }))
        .toBeVisible();
    };

    await open('zlin');
    await page
      .getByRole('region', { name: 'Details of zlin' })
      .getByRole('button', { name: 'Reject' })
      .click();
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Reject' })
      .click();
    await open('lab');
    refuse();
    await expect.poll(() => ctx.link.refusalOf('zlin')).toBeDefined();
    // The panel is about another server now, so the list at the top says it.
    await expect
      .element(
        page.getByRole('region', { name: 'Details of lab' }).getByRole('alert'),
      )
      .not.toBeInTheDocument();
    await expect
      .element(
        page
          .getByRole('region', { name: '1 server waits for approval' })
          .getByRole('alert'),
      )
      .toBeVisible();

    await open('zlin');
    expect(page.getByRole('alert').elements()).toHaveLength(1);

    await open('lab');
    await open('zlin');
    await expect.element(page.getByRole('alert')).not.toBeInTheDocument();
  });

  // Rule 19.
  it('lists the servers that wait at the top, and approves from there', async () => {
    const approve = 'POST /api/v1/links/fractal/nodes/zlin/approve';
    const approved = vi.fn<Handler>(() => json(200, linkOf()));
    const ctx = appContext({ ...fractalAnswers(), [approve]: approved });
    await render(Fractal, { props: { ctx } });
    const requests = page.getByRole('region', {
      name: '1 server waits for approval',
    });
    await expect
      .element(requests.getByRole('group', { name: 'Fingerprint of zlin' }))
      .toMatchTextContent(/UDXU 4RCS/);
    await expect
      .element(
        requests.getByText(
          /A request stays for 24 hours after the server last asked/,
        ),
      )
      .toBeVisible();

    await requests.getByRole('button', { name: 'Approve' }).click();
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Approve' })
      .click();

    await expect.poll(() => approved.mock.calls.length).toBe(1);
    expect(approved.mock.calls[0]?.[0].body).toMatch(/"public_key":"UDXU4RCS/);
  });

  // Every printer has a UUID for its name, and a server may have one too.
  it('lists and rejects a server that is named like a printer', async () => {
    const id = '0c8f3a52-6f0e-4b1d-9a77-3f0e5a1c2d4b';
    const nodes = [nodeOf(id, { admission: 'pending', alive: false })];
    const rejected = vi.fn(() => json(200, linkOf({ nodes: [] })));
    await drawPage({
      ...fractalAnswers({ link: linkOf({ nodes }) }),
      [`POST /api/v1/links/fractal/nodes/${id}/reject`]: rejected,
    });
    const requests = page.getByRole('region', {
      name: '1 server waits for approval',
    });

    await expect
      .element(requests.getByRole('button', { name: 'Approve' }))
      .toBeVisible();
    await expect
      .element(page.getByRole('treeitem', { name: new RegExp(`^${id}`) }))
      .toBeVisible();
    await requests.getByRole('button', { name: 'Reject' }).click();
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Reject' })
      .click();

    await expect.poll(() => rejected.mock.calls.length).toBe(1);
  });

  // The control a person used leaves the page with its server (svelte-5.md).
  it.each([
    ['Approve', '2 servers wait for approval', '1 server waits for approval'],
    ['Reject', '2 servers wait for approval', '1 server waits for approval'],
  ])(
    'takes the focus to the servers that still wait after %s',
    async (act, before, after) => {
      const asks = (id: string) => nodeOf(id, { admission: 'pending' });
      const left = linkOf({ nodes: [asks('zlin')] });
      await drawPage({
        ...fractalAnswers({
          link: linkOf({ nodes: [asks('lab'), asks('zlin')] }),
        }),
        [`POST /api/v1/links/fractal/nodes/lab/${act.toLowerCase()}`]: json(
          200,
          left,
        ),
      });
      await page
        .getByRole('region', { name: before })
        .getByRole('button', { name: act })
        .first()
        .click();
      await page
        .getByRole('alertdialog')
        .getByRole('button', { name: act })
        .click();

      await expect
        .element(page.getByRole('heading', { name: after }))
        .toHaveFocus();
    },
  );

  it('takes the focus to the panel after a server was removed', async () => {
    const gone = linkOf({
      nodes: [nodeOf('lab', { admission: 'revoked', alive: false })],
    });
    await drawPage({
      ...fractalAnswers({ link: linkOf({ nodes: [nodeOf('lab')] }) }),
      'POST /api/v1/links/fractal/nodes/lab/revoke': json(200, gone),
    });
    await page.getByRole('treeitem', { name: /^lab/ }).click();
    await page.getByRole('button', { name: 'Remove' }).click();
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Remove' })
      .click();

    await expect
      .element(page.getByRole('heading', { name: 'lab' }))
      .toHaveFocus();
  });

  it('shows the first servers that wait, and the rest when asked', async () => {
    const link = linkOf({
      nodes: Array.from({ length: 12 }, (_, at) =>
        nodeOf(`site-${String(at + 1)}`, { admission: 'pending' }),
      ),
    });
    await render(Fractal, {
      props: { ctx: appContext(fractalAnswers({ link })) },
    });
    const approvals = page
      .getByRole('region', { name: '12 servers wait for approval' })
      .getByRole('button', { name: 'Approve' });
    await expect.element(approvals.first()).toBeVisible();
    expect(approvals.elements()).toHaveLength(3);

    await page.getByRole('button', { name: 'Show all 12' }).click();

    await expect.poll(() => approvals.elements().length).toBe(12);
  });

  it('lists no request to a person who may not decide', async () => {
    const ctx = appContext(fractalAnswers({ allowed: false }));
    await render(Fractal, { props: { ctx } });
    await expect
      .element(page.getByRole('treeitem', { name: /^zlin/ }))
      .toBeVisible();

    await expect
      .element(page.getByRole('region', { name: /waits for approval/ }))
      .not.toBeInTheDocument();
  });

  // Rule 12. One switch for the tree and the map.
  it('narrows to the problems and selects the first one', async () => {
    const ctx = appContext(fractalAnswers());
    await render(Fractal, { props: { ctx } });

    await page.getByRole('button', { name: 'Only problems' }).click();

    await expect
      .element(page.getByRole('region', { name: 'Details of shelf' }))
      .toBeVisible();
    await expect
      .element(page.getByRole('treeitem', { name: /^desk/ }))
      .not.toBeInTheDocument();
  });

  // Rule 17.
  it('opens the panel over the map, and gives the focus back', async () => {
    await drawPage(fractalAnswers(), { shown: 'map' });
    const workshop = page.getByRole('button', { name: /^workshop,/ });
    await expect.element(workshop).toBeVisible();
    await expect
      .element(page.getByRole('region', { name: /^Details of/ }))
      .not.toBeInTheDocument();

    await workshop.click();
    await expect
      .element(page.getByRole('region', { name: 'Details of workshop' }))
      .toBeVisible();

    await page.getByRole('button', { name: 'Close the details' }).click();
    await expect
      .element(page.getByRole('region', { name: /^Details of/ }))
      .not.toBeInTheDocument();
    await expect.element(workshop).toHaveFocus();
  });

  it('closes the panel over the map with Escape from inside it', async () => {
    await drawPage(fractalAnswers(), { shown: 'map' });
    const workshop = page.getByRole('button', { name: /^workshop,/ });
    await workshop.click();
    page.getByRole('button', { name: 'Diagnostics' }).element().focus();

    await userEvent.keyboard('{Escape}');

    await expect
      .element(page.getByRole('region', { name: /^Details of/ }))
      .not.toBeInTheDocument();
    await expect.element(workshop).toHaveFocus();
  });

  it('opens the panel in a sheet where there is no room for it', async () => {
    await page.viewport(390, 800);
    await render(Fractal, { props: { ctx: appContext(fractalAnswers()) } });
    const lab = page.getByRole('treeitem', { name: /^lab/ });
    await expect.element(lab).toBeVisible();
    await expect.element(page.getByRole('dialog')).not.toBeInTheDocument();

    await lab.click();

    await expect
      .element(page.getByRole('dialog', { name: 'Details of lab' }))
      .toBeVisible();
  });

  it('takes the view from its address', async () => {
    const ctx = appContext(fractalAnswers(), { search: '?view=map' });
    await render(Fractal, { props: { ctx } });

    await expect
      .element(page.getByRole('group', { name: 'Map of the network' }))
      .toBeVisible();
    await expect.element(page.getByRole('tree')).not.toBeInTheDocument();
  });

  it('writes the chosen view into its address', async () => {
    const go = vi.fn();
    const ctx = appContext(fractalAnswers(), { go });
    await render(Fractal, { props: { ctx } });

    await page.getByRole('radio', { name: 'Map' }).click();

    expect(go).toHaveBeenCalledWith('/fractal?view=map', { replace: true });
  });

  // ADR-20261222-ayn rules 14 and 17.
  it('opens the branch of a group in the tree, with the same panel', async () => {
    const many = Array.from({ length: 11 }, (_, at) =>
      nodeOf(`site-${String(at + 1)}`),
    );
    await drawPage(fractalAnswers({ link: linkOf({ nodes: many }) }), {
      shown: 'map',
    });

    await page.getByRole('button', { name: /^11 servers, Connected/ }).click();

    await expect
      .element(page.getByRole('treeitem', { name: /^site-1 / }))
      .toBeVisible();
    // The mark a person pressed is gone, so its row in the tree has the focus.
    await expect
      .element(page.getByRole('treeitem', { name: /^brno/ }))
      .toHaveFocus();
    await expect
      .element(page.getByRole('region', { name: 'Details of brno' }))
      .toBeVisible();
  });
});
