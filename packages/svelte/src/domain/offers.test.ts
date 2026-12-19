import { describe, expect, it } from 'vitest';

import {
  mayControl,
  mayTakeFilament,
  mayTakeFiles,
  onlyReadsStatus,
} from './offers';

const STATUS_READ_VERB = 'core.command.send_state_info';

const asked = (capabilities: string[] | null) => ({
  control: mayControl({ capabilities }),
  files: mayTakeFiles({ capabilities }),
  filament: mayTakeFilament({ capabilities }),
  watched: onlyReadsStatus({ capabilities }),
});

const everything = {
  control: true,
  files: true,
  filament: true,
  watched: false,
};

describe('what a printer offers', () => {
  it('reads a printer that only reports its status as one that does none of it', () => {
    expect(asked([STATUS_READ_VERB])).toEqual({
      control: false,
      files: false,
      filament: false,
      watched: true,
    });
  });

  it('reads a filament printer as one that may do everything', () => {
    expect(
      asked([
        'core.command.load_filament',
        'core.command.start_print',
        STATUS_READ_VERB,
      ]),
    ).toEqual(everything);
  });

  // A firmware image is dropped to be flashed, so a printer with no
  // start_print still takes files.
  it('reads a printer with only a flash as one that may take files', () => {
    expect(asked(['core.command.flash'])).toEqual(everything);
  });

  it('takes a list that is null or empty, as an offline printer has, as unknown', () => {
    expect(asked(null)).toEqual(everything);
    expect(asked([])).toEqual(everything);
    expect(onlyReadsStatus(undefined)).toBe(false);
  });
});
