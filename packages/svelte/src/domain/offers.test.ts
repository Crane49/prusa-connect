import { describe, expect, it } from 'vitest';

import { mayControl, mayOffer, mayTakeFilament, mayTakeFiles } from './offers';

const START_PRINT_VERB = 'core.command.start_print';
const STATUS_READ_VERB = 'core.command.send_state_info';

const prusa = {
  capabilities: [
    'core.command.load_filament',
    START_PRINT_VERB,
    STATUS_READ_VERB,
  ],
};
const resin = { capabilities: [STATUS_READ_VERB] };
const unknown = { capabilities: null };

describe('what a printer offers', () => {
  it('reads a filament printer as one that does everything here', () => {
    expect(mayControl(prusa)).toBe(true);
    expect(mayTakeFiles(prusa)).toBe(true);
    expect(mayTakeFilament(prusa)).toBe(true);
  });

  it('reads a printer with only the status read as one that does none of it', () => {
    expect(mayControl(resin)).toBe(false);
    expect(mayTakeFiles(resin)).toBe(false);
    expect(mayTakeFilament(resin)).toBe(false);
  });

  it('takes a record with no verb list as unknown, never as cannot', () => {
    expect(mayControl(unknown)).toBe(true);
    expect(mayTakeFiles(unknown)).toBe(true);
    expect(mayTakeFilament(unknown)).toBe(true);
    expect(mayOffer(undefined, [START_PRINT_VERB])).toBe(true);
  });

  it('takes an empty list, which an offline printer has, as unknown too', () => {
    expect(mayControl({ capabilities: [] })).toBe(true);
    expect(mayTakeFiles({ capabilities: [] })).toBe(true);
    expect(mayTakeFilament({ capabilities: [] })).toBe(true);
  });
});
