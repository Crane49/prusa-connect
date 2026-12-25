import { expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import ChoiceCards from './choice-cards.svelte';

const options = [
  { value: 'auto', title: 'Automatic', note: 'For almost everyone.' },
  { value: 'files', title: 'My own files', badge: 'Used now' },
  { value: 'off', title: 'None' },
];

it('names a card by its title and describes it by the rest', async () => {
  const onchange = vi.fn();
  const { container } = await render(ChoiceCards, {
    props: { label: 'Encryption', value: 'auto', options, onchange },
  });
  const card = (name: string) => page.getByRole('radio', { name, exact: true });

  await expect.element(card('Automatic')).toBeChecked();
  await expect
    .element(card('Automatic'))
    .toHaveAccessibleDescription('For almost everyone.');
  await expect
    .element(card('My own files'))
    .toHaveAccessibleDescription('Used now');
  await expect.element(card('None')).not.toHaveAttribute('aria-describedby');
  await expectNoViolations(container);

  await page.getByText('For almost everyone.').click();
  await card('None').click();
  expect(onchange).toHaveBeenLastCalledWith('off');
});
