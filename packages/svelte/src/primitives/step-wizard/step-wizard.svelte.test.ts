import { createRawSnippet } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import StepWizard from './step-wizard.svelte';

const steps = [
  { id: 'file', label: 'Prepare the file' },
  { id: 'printer', label: 'On the printer' },
  { id: 'done', label: 'Connected' },
];

const text = (words: string) =>
  createRawSnippet(() => ({ render: () => `<p>${words}</p>` }));

const draw = (over: Record<string, unknown> = {}) =>
  render(StepWizard, {
    props: {
      label: 'Steps',
      steps,
      current: 'printer',
      title: 'Set up the printer',
      children: text('the step'),
      ...over,
    },
  });

const states = (): (string | undefined)[] =>
  Array.from(
    document.querySelectorAll<HTMLElement>('[data-slot="step-list-item"]'),
  ).map((one) => one.dataset.state);

describe('StepWizard', () => {
  it('says in a narrow region which step of how many is open', async () => {
    const { container } = await draw();
    container.style.width = '20rem';

    await expect
      .element(page.getByText('Step 2 of 3 · On the printer'))
      .toBeVisible();
    await expect
      .element(page.getByRole('progressbar', { name: 'Steps' }))
      .toBeVisible();
    await expect
      .element(page.getByRole('list', { name: 'Steps' }))
      .not.toBeInTheDocument();
  });

  it('shows the steps down the side of a wide region', async () => {
    const { container } = await draw();
    container.style.width = '64rem';

    await expect
      .element(page.getByRole('list', { name: 'Steps' }))
      .toBeVisible();
    expect(states()).toEqual(['done', 'current', 'upcoming']);
    await expectNoViolations(container);
  });

  it('draws every step as done at the end', async () => {
    await draw({ current: 'done', finished: true });

    expect(states()).toEqual(['done', 'done', 'done']);
  });

  it('takes the focus to the heading when a step opens by itself', async () => {
    const { rerender } = await draw({ onback: vi.fn() });
    const status = page.getByRole('status');
    await expect.element(status).toHaveTextContent('');
    (
      page.getByRole('button', { name: 'Back' }).element() as HTMLElement
    ).focus();

    await rerender({ current: 'done', title: 'It works', onback: undefined });

    await expect
      .element(page.getByRole('heading', { name: 'It works' }))
      .toHaveFocus();
    await expect.element(status).toHaveTextContent('Connected: step 3 of 3');
  });

  it('takes the focus past a heading drawn above the step', async () => {
    const { rerender } = await draw({
      onback: vi.fn(),
      before: createRawSnippet(() => ({ render: () => '<h2>Waiting</h2>' })),
    });
    (
      page.getByRole('button', { name: 'Back' }).element() as HTMLElement
    ).focus();

    await rerender({ current: 'done', title: 'It works', onback: undefined });

    await expect
      .element(page.getByRole('heading', { name: 'It works' }))
      .toHaveFocus();
  });

  it('leaves the focus outside the wizard where it is', async () => {
    const { rerender } = await draw();
    const outside = document.createElement('button');
    document.body.append(outside);
    outside.focus();

    await rerender({ current: 'done', title: 'It works' });
    await expect
      .element(page.getByRole('status'))
      .toHaveTextContent('Connected: step 3 of 3');

    expect(document.activeElement).toBe(outside);
    outside.remove();
  });

  it('has a footer only when there is something to press', async () => {
    const onback = vi.fn();
    const { rerender } = await draw();
    const back = page.getByRole('button', { name: 'Back' });
    await expect
      .element(page.getByRole('navigation', { name: /between the steps/ }))
      .not.toBeInTheDocument();

    await rerender({ onback });
    await back.click();
    expect(onback).toHaveBeenCalledOnce();

    await rerender({ backDisabled: true });
    await expect.element(back).toBeDisabled();
  });
});
