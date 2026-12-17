// The authority a browser or PrusaSlicer trusts is offered in PEM, under a
// name PrusaSlicer's file dialog lists. PrusaSlicer's libcurl refuses a DER
// file as its HTTPS CA file with error 77.
import { describe, expect, it } from 'vitest';

import {
  PRINTER_AUTHORITY_FILE,
  TRUSTED_AUTHORITY_FILE,
  authorityPem,
} from './certificate-download';
import { AUTHORITY_DER, AUTHORITY_PEM } from './test/authority';

describe('authorityPem', () => {
  it('writes the file openssl writes for the same certificate', () => {
    expect(authorityPem(AUTHORITY_DER)).toBe(AUTHORITY_PEM);
  });

  it('ignores line breaks inside the base64', () => {
    expect(authorityPem(AUTHORITY_DER.replace(/(.{76})/gu, '$1\n'))).toBe(
      AUTHORITY_PEM,
    );
  });
});

describe('the file names', () => {
  it('names the trusted authority with an extension PrusaSlicer lists', () => {
    expect(TRUSTED_AUTHORITY_FILE).toBe('prusa-connect-ca.crt');
  });

  it('keeps the name the printer firmware loads', () => {
    expect(PRINTER_AUTHORITY_FILE).toBe('connect.der');
  });
});
