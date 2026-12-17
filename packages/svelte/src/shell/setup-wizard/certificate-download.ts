import type { SetupCertificates } from '../../data';

/**
 * The authority for a printer's USB stick. The firmware loads only this
 * name, and only in DER.
 */
export const PRINTER_AUTHORITY_FILE = 'connect.der';

/**
 * The authority for a browser, an operating system, PrusaSlicer and curl, in
 * PEM. PrusaSlicer's libcurl reads a CA file only in PEM, and its file dialog
 * lists only `.crt` and `.pem` files.
 */
export const TRUSTED_AUTHORITY_FILE = 'prusa-connect-ca.crt';

// RFC 7468 puts 64 base64 characters on each line of a PEM file.
const PEM_LINE = /.{1,64}/gu;

/**
 * The authority as a PEM file, from the base64 DER the server answers with.
 * PEM is that same base64, in lines of 64 between the two markers.
 */
export const authorityPem = (der: string): string =>
  [
    '-----BEGIN CERTIFICATE-----',
    ...(der.replace(/\s/gu, '').match(PEM_LINE) ?? []),
    '-----END CERTIFICATE-----',
    '',
  ].join('\n');

const save = (file: Blob, filename: string): void => {
  const url = URL.createObjectURL(file);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  URL.revokeObjectURL(url);
};

/**
 * Saves the authority the server made as `connect.der`, for a printer. It
 * comes in base64 inside the answer, so a browser saves it without asking the
 * server again.
 */
export const downloadPrinterAuthority = (made: SetupCertificates): void => {
  const bytes = Uint8Array.from(atob(made.printer_authority), (c) =>
    c.charCodeAt(0),
  );
  save(
    new Blob([bytes], { type: 'application/pkix-cert' }),
    PRINTER_AUTHORITY_FILE,
  );
};

/**
 * Saves the same authority as `prusa-connect-ca.crt` in PEM, for a browser,
 * an operating system or PrusaSlicer to trust.
 */
export const downloadTrustedAuthority = (made: SetupCertificates): void => {
  save(
    new Blob([authorityPem(made.printer_authority)], {
      type: 'application/x-pem-file',
    }),
    TRUSTED_AUTHORITY_FILE,
  );
};
