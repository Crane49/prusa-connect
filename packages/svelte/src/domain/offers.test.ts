import { describe, expect, it } from 'vitest';

import {
  mayControl,
  mayListFiles,
  mayTakeFilament,
  mayTakeFiles,
  onlyReads,
} from './offers';

const STATUS_READ_VERB = 'core.command.send_state_info';

const asked = (capabilities: string[] | null) => ({
  control: mayControl({ capabilities }),
  files: mayTakeFiles({ capabilities }),
  filament: mayTakeFilament({ capabilities }),
  lists: mayListFiles({ capabilities }),
  watched: onlyReads({ capabilities }),
});

const everything = {
  control: true,
  files: true,
  filament: true,
  lists: true,
  watched: false,
};

describe('what a printer offers', () => {
  it('reads a printer that only reports its status as one that does none of it', () => {
    expect(asked([STATUS_READ_VERB])).toEqual({
      control: false,
      files: false,
      filament: false,
      lists: false,
      watched: true,
    });
  });

  // A Formlabs printer with a Dashboard lists its print runs and takes
  // nothing: a Files tab to read, and no upload, controls or heads.
  it('reads a printer that only reads its status and its files as one that lists them', () => {
    expect(
      asked([
        STATUS_READ_VERB,
        'core.command.send_info',
        'core.command.send_file_info',
      ]),
    ).toEqual({
      control: false,
      files: false,
      filament: false,
      lists: true,
      watched: true,
    });
  });

  it('does not list files for a printer that reads its storages but no file', () => {
    expect(asked([STATUS_READ_VERB, 'core.command.send_info']).lists).toBe(
      false,
    );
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
    expect(onlyReads(undefined)).toBe(false);
    expect(mayListFiles(undefined)).toBe(true);
  });
});
