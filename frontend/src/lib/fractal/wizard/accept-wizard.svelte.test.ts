import {
  Link,
  type LinkInstance,
  type LinkNode,
  type LinkProcedure,
  LinkSetup,
} from '@prusa/connect-ui/data';
import { describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import {
  acceptedLinkOf,
  IN_A_DAY,
  INSTALL,
  nodeOf,
  setupLinkOf,
} from '../../../test/fractal-samples';
import {
  type Answer,
  type Handler,
  json,
  problem,
  stubClient,
} from '../../../test/stub';
import { AcceptFlow } from './accept-flow.svelte';
import AcceptWizard from './accept-wizard.svelte';

const ACCEPT = 'POST /api/v1/links/fractal/accept';

const KEPT = 'pcl.fractal.accept';
/** The storage of a tab, which a reload keeps. */
const tab = (kept?: Record<string, unknown>) => {
  const items = new Map<string, string>(
    kept === undefined ? [] : [[KEPT, JSON.stringify(kept)]],
  );

  return {
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
    removeItem: (key: string) => void items.delete(key),
    kept: () =>
      JSON.parse(items.get(KEPT) ?? 'null') as Record<string, unknown> | null,
  };
};

const draw = async (
  answer: Answer | Handler = json(200, acceptedLinkOf()),
  {
    link,
    host = 'hq.example.com',
    decide,
    storage,
  }: {
    link?: LinkInstance;
    host?: string;
    decide?: Answer | Handler;
    storage?: ReturnType<typeof tab>;
  } = {},
) => {
  let items = link === undefined ? [] : [link];
  const stub = stubClient({
    'GET /api/v1/links': () => json(200, { items }),
    [ACCEPT]: answer,
    'POST /api/v1/access/check': json(200, { allowed: true }),
    'GET /api/v1/links/fractal': json(200, setupLinkOf()),
    ...(decide === undefined
      ? {}
      : {
          'POST /api/v1/links/fractal/nodes/zlin/approve': decide,
          'POST /api/v1/links/fractal/nodes/zlin/reject': decide,
        }),
  });
  const links = new Link(stub.client);
  await Promise.all([links.load(), links.readAccess()]);
  const flow = new AcceptFlow(new LinkSetup(stub.client, links), host, {
    storage: storage ?? null,
  });
  const { unmount } = await render(AcceptWizard, {
    props: { begin: () => flow, link: links },
  });

  return {
    flow,
    links,
    unmount,
    /** What the server reads as its links from now on. */
    now: (next: LinkInstance) => {
      items = [next];
    },
    decided: () =>
      stub.calls
        .map(({ path }) => /nodes\/(.+)$/.exec(path)?.[1])
        .filter((one) => one !== undefined),
    sent: () =>
      stub.calls
        .filter(({ path }) => path.endsWith('/fractal/accept'))
        .map(({ query, body }) => ({
          dry: query === 'dry_run=true',
          body: JSON.parse(body ?? '{}') as Record<string, unknown>,
        })),
  };
};

/** A server that accepts others already, with the given encryption. */
const usesNow = (tls: 'auto' | 'files' | 'off'): LinkInstance => ({
  ...setupLinkOf({ ...acceptedLinkOf().procedure, tls }),
  accepting: true,
  enrolment: 'explicit',
});

/** A server that accepts others already, with the given servers below. */
const above = (...nodes: LinkNode[]): LinkInstance => ({
  ...usesNow('auto'),
  nodes,
});
const zlin = (over: Partial<LinkNode> = {}): LinkNode =>
  nodeOf('zlin', {
    admission: 'pending',
    alive: false,
    expires_at: IN_A_DAY,
    ...over,
  });

const next = page.getByRole('button', { name: 'Next' });
const again = page.getByRole('button', { name: 'Check again' });
const change = page.getByRole('button', { name: 'Change the settings' });
const finish = page.getByRole('button', {
  name: 'Save and let servers connect',
});
const step = (title: string) => page.getByRole('heading', { name: title });
const ready = step('Check the settings');
const handOut = step('Connect the other server');
const address = page.getByRole('textbox', { name: 'Address of this server' });
const openEncryption = () =>
  page.getByRole('button', { name: /^Encryption/ }).click();

describe('the wizard to accept servers', () => {
  it('checks with a dry run, then asks again before the real call', async () => {
    const { sent } = await draw();
    const body = { address: 'hq.example.com', ask_first: true, tls: 'auto' };

    await next.click();
    await expect.element(ready).toBeVisible();
    await expect
      .element(page.getByText('Wait for your approval'))
      .toBeVisible();
    expect(sent()).toEqual([{ dry: true, body }]);

    await finish.click();
    await expect.element(handOut).toBeVisible();
    expect(sent()).toEqual([
      { dry: true, body },
      { dry: false, body },
    ]);
  });

  // ADR-20261222-ayn rule 25.
  it('hands out the address, the fingerprint and the ports', async () => {
    await draw();
    await next.click();
    await finish.click();

    await expect
      .element(page.getByRole('textbox', { name: 'Address of this server' }))
      .toHaveValue('hq.example.com');
    await expect
      .element(
        page.getByRole('group', { name: 'Fingerprint of hq.example.com' }),
      )
      .toMatchTextContent(/3A 5F 0C 91/);
    await page
      .getByRole('button', { name: 'Ports the other servers need' })
      .click();
    await expect
      .element(page.getByText(/has a firewall, open these ports/))
      .toBeVisible();
    // The other server asks for the numbers by these names.
    await expect.element(page.getByText('Port for messages')).toBeVisible();
    await expect.element(page.getByText('7422/tcp')).toBeVisible();
    await expect.element(page.getByText(/ports:/)).not.toBeInTheDocument();
  });

  it('gives the lines of a compose file for a server in a container', async () => {
    await draw(json(200, acceptedLinkOf(true)));
    await next.click();
    await finish.click();

    await expect.element(page.getByText(/"4222:4222"/)).toBeVisible();
  });

  it('says that it installs the extension only when it is missing', async () => {
    await draw();
    await expect
      .element(page.getByText(/install the Fractal extension/))
      .toBeVisible();
  });

  it('shows what the extension asks for before the real call installs it', async () => {
    const { sent } = await draw(({ query }) =>
      json(200, {
        ...acceptedLinkOf(),
        procedure: {
          ...setupLinkOf().procedure,
          ...(query === 'dry_run=true' ? { install: INSTALL } : {}),
        },
      }),
    );
    await next.click();

    const asks = page.getByRole('region', {
      name: 'This server installs the Fractal extension 1.0.0',
    });
    for (const line of [
      /^See the printers/,
      /^Control the printers/,
      /^Read every file/,
      /TCP port 8443/,
      /folder of its own/,
    ]) {
      await expect.element(asks.getByText(line)).toBeVisible();
    }
    expect(sent().every(({ dry }) => dry)).toBe(true);
  });

  it('shows a request it has no words for as the extensions page does', async () => {
    const { requests, ...release } = INSTALL;
    const install = {
      ...release,
      requests: { ...requests, permissions: ['administer'], records_mib: 16 },
    };
    await draw(json(200, setupLinkOf({ install })));
    await next.click();

    await expect.element(page.getByText('Permission administer')).toBeVisible();
    await expect
      .element(page.getByText(/^16 MiB for its records/))
      .toBeVisible();
  });

  it('asks for nothing on a server that has the extension', async () => {
    await draw(undefined, { link: setupLinkOf() });
    await next.click();

    await expect.element(finish).toBeVisible();
    await expect
      .element(page.getByText(/installs the Fractal extension/))
      .not.toBeInTheDocument();
  });

  // The administrator of another server may ask for the values at any time.
  it('opens a set up server on the values to hand out', async () => {
    await draw(undefined, {
      host: 'other.example',
      link: acceptedLinkOf(),
    });
    await expect.element(handOut).toBeVisible();

    await change.click();
    await expect
      .element(step('Where other servers reach this one'))
      .toHaveFocus();
    await expect.element(address).toHaveValue('hq.example.com');
    await expect
      .element(page.getByText(/install the Fractal extension/))
      .not.toBeInTheDocument();
  });

  // ADR-20261222-ayn rule 25.
  it.each([
    ['auto', /Certificates this/],
    ['files', 'My own certificate files'],
    ['off', 'No encryption'],
  ] as const)(
    'starts with the encryption the server has and sends none, %s',
    async (tls, name) => {
      const link = usesNow(tls);
      const { sent } = await draw(json(200, link), { link });
      await change.click();
      if (tls === 'auto') await openEncryption();
      const current = page.getByRole('radio', { name });
      await expect.element(current).toBeChecked();
      await expect.element(page.getByText('Used now')).toBeVisible();

      await next.click();
      await expect.element(ready).toBeVisible();
      await expect.element(page.getByText(name)).toBeVisible();
      await expect
        .element(page.getByText(/only while no other server is below/))
        .not.toBeInTheDocument();
      await finish.click();
      await expect.poll(sent).toHaveLength(2);
      const body = { address: 'hq.example.com' };
      expect(sent().map((one) => one.body)).toEqual([body, body]);

      await expect.element(handOut).toBeVisible();
      const fingerprint = page.getByRole('group', { name: /^Fingerprint/ });
      if (tls === 'auto') await expect.element(fingerprint).toBeVisible();
      else await expect.element(fingerprint).not.toBeInTheDocument();
    },
  );

  it('says when this server takes a new encryption', async () => {
    const link = usesNow('off');
    const { sent } = await draw(undefined, { link });
    await change.click();
    // Nothing changes yet, so there is nothing to agree to again.
    await expect
      .element(page.getByText(/Anyone on the network can read/))
      .toBeVisible();
    await expect.element(next).toBeEnabled();
    await expect.element(page.getByRole('checkbox')).not.toBeInTheDocument();

    await page.getByRole('radio', { name: /Certificates this/ }).click();
    await next.click();

    await expect.element(finish).toBeVisible();
    await expect
      .element(page.getByText('This changes the encryption of this server'))
      .toBeVisible();
    await expect
      .element(page.getByText(/only while no other server is below/))
      .toBeVisible();
    expect(sent()[0]?.body).toMatchObject({ tls: 'auto' });
  });

  it('takes other files only when all three are given', async () => {
    const { sent } = await draw(undefined, { link: usesNow('files') });
    await change.click();
    const file = (name: string) => page.getByRole('textbox', { name });
    await expect
      .element(page.getByText(/keeps the files it uses now/))
      .toBeVisible();
    await expect.element(next).toBeEnabled();

    await file('Certificate file').fill('/c/new.crt');
    await expect.element(next).toBeDisabled();
    await file('Private key file').fill('/c/new.key');
    await file('Certificate authority file').fill('/c/ca.crt');
    await next.click();

    await expect
      .element(page.getByText('This changes the encryption of this server'))
      .toBeVisible();
    expect(sent()[0]?.body).toMatchObject({
      tls: 'files',
      tls_files: { certificate: '/c/new.crt' },
    });
  });

  // ADR-20261222-ayn rule 25.
  it('goes on with the encryption kept after the server refused a new one', async () => {
    const link = usesNow('auto');
    const { sent } = await draw(
      ({ body }) =>
        body?.includes('"tls"') === true
          ? problem(409, 'core.resource/LINK_ENCRYPTION_IN_USE', {
              servers: 'lab, workshop',
            })
          : json(200, link),
      { link },
    );
    await change.click();
    await openEncryption();
    await page.getByRole('radio', { name: 'No encryption' }).click();
    await page
      .getByRole('checkbox', { name: /connection without encryption/ })
      .click();
    await next.click();

    const refusal = page.getByText(
      'The servers below use the current encryption',
    );
    await expect.element(refusal).toBeVisible();
    await expect.element(page.getByText('lab, workshop')).toBeVisible();

    await page.getByRole('radio', { name: /Certificates this/ }).click();
    await expect.element(refusal).not.toBeInTheDocument();
    await next.click();
    await expect.element(finish).toBeVisible();
    expect(sent().map(({ dry, body }) => [dry, 'tls' in body])).toEqual([
      [true, true],
      [true, false],
    ]);
  });

  // A link that does not run says nothing about how servers connect.
  it('says nothing about approval when it cannot read the setting', async () => {
    const { sent } = await draw(undefined, { link: acceptedLinkOf() });
    await change.click();
    await next.click();

    await expect.element(ready).toBeVisible();
    await expect.element(page.getByText('New servers')).not.toBeInTheDocument();
    expect(sent()[0]?.body).toEqual({ address: 'hq.example.com' });
  });

  it('offers no address that only this server reaches', async () => {
    await draw(undefined, { host: 'localhost' });

    await expect.element(address).toHaveValue('');
    await expect.element(next).toBeDisabled();
  });

  it('leaves encryption out only after the person agrees to it', async () => {
    const { sent } = await draw();
    await openEncryption();
    await page.getByRole('radio', { name: 'No encryption' }).click();
    const agree = page.getByRole('checkbox', {
      name: 'I accept a connection without encryption',
    });

    await expect
      .element(page.getByText(/Anyone on the network can read/))
      .toBeVisible();
    await expect.element(next).toBeDisabled();

    await agree.click();
    await expect.element(next).toBeEnabled();
    // The consent does not outlive a change of mind.
    await page.getByRole('radio', { name: /Certificates this/ }).click();
    await page.getByRole('radio', { name: 'No encryption' }).click();
    await expect.element(agree).not.toBeChecked();
    await expect.element(next).toBeDisabled();

    await agree.click();
    await next.click();
    await expect.poll(sent).toHaveLength(1);
    expect(sent()[0]?.body).toMatchObject({
      tls: 'off',
      accept_cleartext: true,
    });
  });

  it('sends the paths of own certificate files', async () => {
    const { sent } = await draw();
    await openEncryption();
    await page.getByRole('radio', { name: 'My own certificate files' }).click();
    await page
      .getByRole('textbox', { name: 'Certificate file' })
      .fill('/c/link.crt');
    await page
      .getByRole('textbox', { name: 'Private key file' })
      .fill('/c/link.key');
    await expect.element(next).toBeDisabled();
    await page
      .getByRole('textbox', { name: 'Certificate authority file' })
      .fill('/c/ca.crt');
    await next.click();

    await expect.poll(sent).toHaveLength(1);
    expect(sent()[0]?.body).toMatchObject({
      tls: 'files',
      tls_files: {
        certificate: '/c/link.crt',
        key: '/c/link.key',
        authority: '/c/ca.crt',
      },
    });
  });

  it.each([
    ['LINK_DECLARED_IN_FILE', { file: '/etc/connect.yaml' }],
    ['LINK_DATA_ELSEWHERE', { folder: '/var/lib/fractal' }],
  ])('stays on the step when the check answers %s', async (code, params) => {
    const { sent } = await draw(problem(409, `core.resource/${code}`, params));
    await next.click();

    await expect.element(page.getByRole('alert')).toMatchTextContent(code);
    await expect
      .element(page.getByText(Object.values(params)[0] ?? '', { exact: true }))
      .toBeVisible();
    await expect.element(address).toBeVisible();
    await expect.element(again).toBeEnabled();
    expect(sent().every(({ dry }) => dry)).toBe(true);
  });

  it('sends what the server checked, whatever was edited meanwhile', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { flow, sent } = await draw(({ query }) =>
      query === 'dry_run=true'
        ? new Promise((resolve) => {
            answer = resolve;
          })
        : json(200, acceptedLinkOf()),
    );
    await next.click();
    await expect.poll(sent).toHaveLength(1);
    const field = address.element() as HTMLInputElement;
    field.focus();
    expect(document.activeElement).not.toBe(field);

    flow.draft.address = 'other.example';
    flow.draft.encryption.choice = 'off';
    answer(json(200, setupLinkOf()));
    await expect.element(finish).toBeVisible();
    await expect.element(page.getByText('hq.example.com')).toBeVisible();
    await expect
      .element(page.getByText('No encryption'))
      .not.toBeInTheDocument();

    await finish.click();
    await expect.poll(sent).toHaveLength(2);
    expect(sent()[1]?.body).toEqual(sent()[0]?.body);
  });

  it('shows that the server accepts others although its answer was lost', async () => {
    const { now, sent } = await draw(({ query }) => {
      if (query === 'dry_run=true') return json(200, setupLinkOf());
      now(acceptedLinkOf());

      return Promise.reject(new TypeError('the connection was cut'));
    });
    await next.click();
    await finish.click();

    await expect.element(handOut).toBeVisible();
    expect(sent().filter(({ dry }) => !dry)).toHaveLength(1);
  });

  it('does not call a lost answer a failure while the server may be at work', async () => {
    const link = usesNow('auto');
    const { now } = await draw(
      ({ query }) =>
        query === 'dry_run=true'
          ? json(200, link)
          : Promise.reject(new TypeError('the connection was cut')),
      { link },
    );
    await change.click();
    await address.fill('new.example.com');
    await next.click();
    await finish.click();

    // The server accepted others before too, and not as it was asked now.
    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent(/may still be working on it/);
    // A second request would start it again, and the lead is not true any more.
    await expect.element(finish).not.toBeInTheDocument();
    await expect
      .element(page.getByText(/Nothing has changed on this server yet/))
      .not.toBeInTheDocument();
    const look = page.getByRole('button', { name: 'Check the state' });
    await look.click();
    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent(/may still be working on it/);

    now({
      ...link,
      procedure: {
        ...acceptedLinkOf().procedure,
        address: 'new.example.com',
      } as LinkProcedure,
    });
    await look.click();
    await expect.element(handOut).toBeVisible();
  });

  // ADR-20261222-ayn rule 24.
  it('comes back to the check after a reload', async () => {
    const storage = tab();
    const first = await draw(undefined, { storage });
    await address.fill('new.example.com');
    await openEncryption();
    await page.getByRole('radio', { name: 'My own certificate files' }).click();
    for (const name of [
      'Certificate file',
      'Private key file',
      'Certificate authority file',
    ]) {
      await page.getByRole('textbox', { name }).fill('/c/some');
    }
    await next.click();
    await expect.element(ready).toBeVisible();
    const body = first.sent()[0]?.body;
    await first.unmount();

    const { sent } = await draw(undefined, { storage });
    await expect.element(ready).toBeVisible();
    expect(sent()).toEqual([{ dry: true, body }]);

    await finish.click();
    await expect.element(handOut).toBeVisible();
    expect(storage.kept()).toBeNull();
  });

  it('forgets a change of a set up server once the person left the page', async () => {
    const storage = tab();
    const { unmount } = await draw(undefined, {
      link: usesNow('auto'),
      storage,
    });
    await change.click();
    await address.fill('new.example.com');
    await expect.poll(storage.kept).toMatchObject({
      step: 'server',
      address: 'new.example.com',
    });

    await unmount();
    expect(storage.kept()).toBeNull();
  });

  it('starts as usual from a draft it cannot read', async () => {
    await draw(undefined, {
      storage: tab({ step: 7, address: null, encryption: { choice: 'best' } }),
    });

    await expect.element(address).toHaveValue('hq.example.com');
    await expect.element(next).toBeEnabled();
  });

  it('takes the address of the web page without its port', async () => {
    const { sent } = await draw();
    await address.fill('http://hq.example.com:18310/fractal');
    await next.click();

    await expect.poll(() => sent()[0]?.body.address).toBe('hq.example.com');
  });

  it('marks the address and the file the server refused', async () => {
    let location = 'body.address';
    await draw(() =>
      problem(422, 'core.validation/REQUEST_INVALID', {
        location,
        reason: 'the reason',
      }),
    );
    await next.click();
    await expect
      .element(address)
      .toHaveAccessibleDescription(/without a port\. .*without a port\./);
    await expect
      .element(page.getByText(/did not accept what was entered/))
      .not.toBeInTheDocument();

    await openEncryption();
    await page.getByRole('radio', { name: 'My own certificate files' }).click();
    const files = ['Certificate file', 'Private key file'].map((name) =>
      page.getByRole('textbox', { name }),
    );
    const authority = page.getByRole('textbox', {
      name: 'Certificate authority file',
    });
    for (const file of [...files, authority]) await file.fill('/c/some');
    await expect.element(address).not.toHaveAttribute('aria-invalid');

    location = 'body.tls_files.authority';
    await next.click();
    await expect.element(authority).toHaveAttribute('aria-invalid', 'true');
    for (const file of files) {
      await expect.element(file).not.toHaveAttribute('aria-invalid');
    }
  });

  // The button a person pressed cannot hold the focus meanwhile.
  it('holds the focus while it works, and takes it to what went wrong', async () => {
    let answer: (response: Response) => void = () => undefined;
    await draw(
      () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    );
    const held = () => document.activeElement?.textContent.trim();
    await next.click();
    await expect.poll(held).toBe('Checking the settings');

    answer(
      problem(422, 'core.validation/REQUEST_INVALID', {
        location: 'body.address',
        reason: 'the reason',
      }),
    );
    await expect.element(address).toHaveFocus();

    await again.click();
    await expect.poll(held).toBe('Checking the settings');
    answer(problem(409, 'core.resource/LINK_CHANGED'));
    await expect.poll(held).toMatch(/Someone else changed/);
  });

  it('sends one real call for two presses', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { sent } = await draw(({ query }) =>
      query === 'dry_run=true'
        ? json(200, setupLinkOf())
        : new Promise((resolve) => {
            answer = resolve;
          }),
    );
    await next.click();
    await finish.dblClick();
    await expect
      .element(page.getByRole('button', { name: 'Back' }))
      .toBeDisabled();
    expect(sent().filter(({ dry }) => !dry)).toHaveLength(1);

    answer(json(200, acceptedLinkOf()));
    await expect.element(handOut).toHaveFocus();
  });
});

// ADR-20261222-ayn rule 25.
describe('the step that approves a server', () => {
  const approve = page.getByRole('button', { name: 'Approve zlin' });
  const reject = page.getByRole('button', { name: 'Reject zlin' });

  it('opens when a server asks, and approves it here', async () => {
    const { decided, links, now } = await draw(undefined, {
      link: above(),
      decide: json(200, above(zlin({ admission: 'admitted' }))),
    });
    await expect.element(handOut).toBeVisible();

    now(above(zlin()));
    await links.load();
    await expect
      .element(
        page.getByText(
          'A request stays for 24 hours after the server last asked.',
        ),
      )
      .toBeVisible();
    await expect
      .element(page.getByRole('group', { name: 'Fingerprint of zlin' }))
      .toMatchTextContent(/UDXU 4RCS/);

    await approve.click();
    await expect.element(page.getByText('zlin is approved')).toBeVisible();
    await expect
      .element(page.getByText('Waiting for another server'))
      .toBeVisible();
    expect(decided()).toEqual(['zlin/approve']);

    now(above(zlin({ admission: 'admitted', alive: true })));
    await links.load();
    await expect.element(page.getByText('zlin is connected')).toBeVisible();
  });

  // Somebody else may approve it on the Fractal page.
  it('shows a server that was approved elsewhere', async () => {
    const { links, now } = await draw(undefined, {
      link: above(nodeOf('lab'), zlin()),
    });
    await expect.element(approve).toBeVisible();

    now(above(nodeOf('lab'), nodeOf('zlin')));
    await links.load();
    await expect.element(page.getByText('zlin is connected')).toBeVisible();
    await expect
      .element(page.getByText('lab is connected'))
      .not.toBeInTheDocument();
  });

  it('opens on a server that asks already', async () => {
    await draw(undefined, { link: above(zlin()) });

    await expect.element(approve).toBeVisible();
  });

  it('stays on a step the person went back to', async () => {
    await draw(undefined, { link: above(zlin()) });
    await page.getByRole('button', { name: 'Back' }).click();

    await expect.element(handOut).toHaveFocus();
  });

  it('rejects only after the person confirms it', async () => {
    const { decided } = await draw(undefined, {
      link: above(zlin()),
      decide: json(200, above()),
    });
    await reject.click();
    expect(decided()).toEqual([]);
    await expect
      .element(page.getByRole('alertdialog'))
      .toHaveAccessibleDescription(
        /keeps sending its request until .* on zlin/,
      );

    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Reject' })
      .click();
    await expect
      .element(page.getByText('Waiting for the first server'))
      .toBeVisible();
    expect(decided()).toEqual(['zlin/reject']);
  });

  // The keyboard and a screen reader keep their place (svelte-5.md).
  it('takes the focus to the step that opens by itself', async () => {
    const { links, now } = await draw(undefined, { link: above() });
    (next.element() as HTMLElement).focus();

    now(above(zlin()));
    await links.load();

    await expect.element(step('Approve the server')).toHaveFocus();
    await expect
      .element(page.getByText('Approve: step 4 of 4'))
      .toBeInTheDocument();
  });

  it.each(['Approve', 'Reject'])(
    'takes the focus to the heading of the step after %s',
    async (act) => {
      await draw(undefined, {
        link: above(zlin()),
        decide: json(
          200,
          act === 'Approve' ? above(zlin({ admission: 'admitted' })) : above(),
        ),
      });
      await page.getByRole('button', { name: `${act} zlin` }).click();
      if (act === 'Reject') {
        await page
          .getByRole('alertdialog')
          .getByRole('button', { name: 'Reject' })
          .click();
      }

      await expect.element(step('Approve the server')).toHaveFocus();
    },
  );

  it('gives the focus back to the button of a decision that failed', async () => {
    await draw(undefined, {
      link: above(zlin()),
      decide: problem(409, 'core.link/NOT_WAITING'),
    });
    await approve.click();
    await expect.element(page.getByRole('alert')).toBeVisible();

    await expect.element(approve).toHaveFocus();
  });

  it('keeps the request with the reason when the decision fails', async () => {
    await draw(undefined, {
      link: above(zlin()),
      decide: problem(409, 'core.link/NOT_WAITING'),
    });
    await approve.click();

    await expect.element(page.getByRole('alert')).toBeVisible();
    await expect.element(approve).toBeEnabled();
  });

  it('approves only the fingerprint the person compared', async () => {
    const keys: unknown[] = [];
    const { links, now } = await draw(undefined, {
      link: above(zlin()),
      decide: ({ body }) => {
        keys.push((JSON.parse(body ?? '{}') as LinkNode).public_key);

        return problem(409, 'core.resource/LINK_REQUEST_CHANGED');
      },
    });
    const shown = page.getByRole('group', { name: 'Fingerprint of zlin' });
    await expect.element(shown).toMatchTextContent(/UDXU 4RCS/);

    const other = 'UABJ7WVQ2XQ3ZKDC4D3QXU7I6F5W5C2Y4V7Q9N1M8K0P6R3T5S2L1H4G';
    now(above(zlin({ public_key: other })));
    await links.load();
    await expect.element(shown).toMatchTextContent(/UABJ 7WVQ/);
    await approve.click();
    await expect
      .element(page.getByText('The request changed while you compared it'))
      .toBeVisible();
    expect(keys).toEqual([zlin().public_key]);

    await approve.click();
    await expect.poll(() => keys).toEqual([zlin().public_key, other]);
  });

  it('asks for nothing on a server that lets everybody in', async () => {
    const open = { ...above(), enrolment: 'inherit' };
    const { links, now } = await draw(undefined, { link: open });
    await next.click();

    await expect.element(step('Servers connect by themselves')).toBeVisible();
    await expect
      .element(page.getByText('Connected servers').first())
      .toBeInTheDocument();
    now({ ...open, nodes: [nodeOf('lab')] });
    await links.load();
    await expect.element(page.getByText('lab is connected')).toBeVisible();
  });

  it('leads to the shared folders and back to the page', async () => {
    await draw(undefined, { link: above() });
    await next.click();

    await expect
      .element(page.getByRole('link', { name: 'Open Storage' }))
      .toHaveAttribute('href', '/storage');
    await expect
      .element(page.getByRole('link', { name: 'Done' }))
      .toHaveAttribute('href', '/fractal');
  });
});
