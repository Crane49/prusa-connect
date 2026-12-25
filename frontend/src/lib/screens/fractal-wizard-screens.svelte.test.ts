import { beforeEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { appContext } from '../../test/app-context';
import {
  acceptedLinkOf,
  fractalAnswers,
  setupLinkOf,
} from '../../test/fractal-samples';
import { json, problem, type Routes } from '../../test/stub';
import { PATHS } from '../routes';
import FractalAccept from './fractal-accept.svelte';
import FractalJoin from './fractal-join.svelte';

const NO_LINK: Routes = {
  ...fractalAnswers({ link: setupLinkOf() }),
  'GET /api/v1/links': json(200, { items: [] }),
};

beforeEach(() => {
  sessionStorage.clear();
});

const step = (name: string) => page.getByRole('heading', { level: 2, name });

// ADR-20261222-ayn rule 24.
describe.each([
  [
    'accept',
    FractalAccept,
    'Let servers connect',
    'Where other servers reach this one',
  ],
  [
    'join',
    FractalJoin,
    'Connect to a server',
    'Which server do you connect to?',
  ],
] as const)('the page of the %s wizard', (_, Screen, title, first) => {
  it('opens on the first step of a server that is not set up', async () => {
    await render(Screen, { props: { ctx: appContext(NO_LINK) } });

    await expect.element(step(first)).toBeVisible();
    await expect
      .element(page.getByRole('heading', { level: 1, name: title }))
      .toBeVisible();
    await expect
      .element(page.getByRole('link', { name: /^Fractal/ }))
      .toHaveAttribute('href', PATHS.fractal);
  });

  it('opens no wizard for a person who may not set the server up', async () => {
    const answers = fractalAnswers({ link: setupLinkOf(), allowed: false });
    await render(Screen, { props: { ctx: appContext(answers) } });

    await expect
      .element(step('You may not change how servers connect'))
      .toBeVisible();
    await expect.element(step(first)).not.toBeInTheDocument();
  });

  // Rule 30.
  it('names the file that declares the network', async () => {
    const link = setupLinkOf(
      {},
      { enabled: false, declared_in_file: '/srv/config.yaml' },
    );
    await render(Screen, {
      props: { ctx: appContext(fractalAnswers({ link })) },
    });

    await expect.element(page.getByText('/srv/config.yaml')).toBeVisible();
    await expect.element(step(first)).not.toBeInTheDocument();
  });

  it('shows a failed read and reads again when asked', async () => {
    let broken = true;
    const ctx = appContext({
      ...NO_LINK,
      'GET /api/v1/links': () =>
        broken ? problem(500, 'core.api/INTERNAL') : json(200, { items: [] }),
    });
    await render(Screen, { props: { ctx } });
    await expect.element(page.getByRole('alert')).toBeVisible();

    broken = false;
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect.element(step(first)).toBeVisible();
  });
});

it('opens a set up server on what to hand out', async () => {
  const ctx = appContext(fractalAnswers({ link: acceptedLinkOf() }));
  await render(FractalAccept, { props: { ctx } });

  await expect.element(step('Connect the other server')).toBeVisible();
});

// ADR-20261222-ayn rule 20.
it('opens the settings of a set up server to change them, once', async () => {
  const go = vi.fn();
  const ctx = appContext(fractalAnswers({ link: acceptedLinkOf() }), {
    go,
    search: '?change=1',
  });
  await render(FractalAccept, { props: { ctx } });

  await expect
    .element(step('Where other servers reach this one'))
    .toBeVisible();
  expect(go).toHaveBeenCalledExactlyOnceWith(PATHS.fractalAccept, {
    replace: true,
  });
});

it('opens a refused server on its name', async () => {
  const link = setupLinkOf(
    { step: 'refused', refusal: 'removed' },
    { uplink: { state: 'denied' } },
  );
  const go = vi.fn();
  const ctx = appContext(fractalAnswers({ link }), { go, search: '?change=1' });
  await render(FractalJoin, { props: { ctx } });

  await expect.element(step('Which server do you connect to?')).toBeVisible();
  await expect
    .element(page.getByLabelText('Name of this server'))
    .toHaveFocus();
  expect(go).toHaveBeenCalledExactlyOnceWith(PATHS.fractalJoin, {
    replace: true,
  });
});

it('goes back to the Fractal page after the request was taken back', async () => {
  let leave: () => void = () => undefined;
  const go = vi.fn(() => {
    leave();
  });
  // The app shell holds every page in it.
  const main = document.createElement('main');
  main.tabIndex = -1;
  document.body.append(main);
  const link = setupLinkOf(
    { step: 'waiting_for_approval', refusal: 'waiting' },
    { uplink: { state: 'denied' } },
  );
  const ctx = appContext(
    {
      ...fractalAnswers({ link }),
      'POST /api/v1/links/fractal/leave': json(200, setupLinkOf()),
    },
    { go },
  );
  const { unmount } = await render(FractalJoin, { props: { ctx } });
  leave = () => void unmount();
  await page.getByRole('button', { name: 'Cancel the request' }).click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: 'Cancel the request' })
    .click();

  await expect.poll(() => go.mock.calls).toEqual([[PATHS.fractal]]);
  await expect.poll(() => document.activeElement).toBe(main);
  main.remove();
});
