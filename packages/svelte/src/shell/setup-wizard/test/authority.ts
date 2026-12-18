// A root certificate made the way the wizard makes one: ECDSA P-256, with the
// same subject. `PEM` is what `openssl req -x509` wrote, and `DER` is the
// base64 of `openssl x509 -outform DER` over it, the form the server answers
// with in `printer_authority`.
import { vi } from 'vitest';

export const AUTHORITY_DER =
  'MIIBpDCCAUqgAwIBAgIUTufEnRpzFQHec4bYIXMpONfBfT0wCgYIKoZIzj0EAwIwODEWMBQGA1UECgwNUHJ1c2EgQ29ubmVjdDEeMBwGA1UEAwwVUHJ1c2EgQ29ubmVjdCBSb290IENBMB4XDTI2MTIxNzA3MzgwOFoXDTM2MTIxNDA3MzgwOFowODEWMBQGA1UECgwNUHJ1c2EgQ29ubmVjdDEeMBwGA1UEAwwVUHJ1c2EgQ29ubmVjdCBSb290IENBMFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAErftLHTljFMtqv9E/tRUjqKWoKzAAlmpIj72DqYzwbL3p2SIfkLjD8T6D+LlozVR4b1+cr1BYtMnElwSqgY0l86MyMDAwHQYDVR0OBBYEFD+00zRi4d1W9Uu6sF7+NdVangNUMA8GA1UdEwEB/wQFMAMBAf8wCgYIKoZIzj0EAwIDSAAwRQIgIiNpryA2lxw4vLr2AhEnG8X6MkWXxm4bZSHdOIlUAigCIQD8pQz6lkptfLjeFam9M+BrmmhYdvzBXv8+jH8YE33Idw==';

export const AUTHORITY_PEM = `-----BEGIN CERTIFICATE-----
MIIBpDCCAUqgAwIBAgIUTufEnRpzFQHec4bYIXMpONfBfT0wCgYIKoZIzj0EAwIw
ODEWMBQGA1UECgwNUHJ1c2EgQ29ubmVjdDEeMBwGA1UEAwwVUHJ1c2EgQ29ubmVj
dCBSb290IENBMB4XDTI2MTIxNzA3MzgwOFoXDTM2MTIxNDA3MzgwOFowODEWMBQG
A1UECgwNUHJ1c2EgQ29ubmVjdDEeMBwGA1UEAwwVUHJ1c2EgQ29ubmVjdCBSb290
IENBMFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAErftLHTljFMtqv9E/tRUjqKWo
KzAAlmpIj72DqYzwbL3p2SIfkLjD8T6D+LlozVR4b1+cr1BYtMnElwSqgY0l86My
MDAwHQYDVR0OBBYEFD+00zRi4d1W9Uu6sF7+NdVangNUMA8GA1UdEwEB/wQFMAMB
Af8wCgYIKoZIzj0EAwIDSAAwRQIgIiNpryA2lxw4vLr2AhEnG8X6MkWXxm4bZSHd
OIlUAigCIQD8pQz6lkptfLjeFam9M+BrmmhYdvzBXv8+jH8YE33Idw==
-----END CERTIFICATE-----
`;

/** A file the page saved, by the name the browser gives it. */
export interface Saved {
  name: string;
  file: Blob;
}

/**
 * Catches what the page saves through a link to an object URL, and keeps
 * the browser from saving it. Restore with `vi.restoreAllMocks()`.
 */
export const catchSaves = (): Saved[] => {
  const files = new Map<string, Blob>();
  const saved: Saved[] = [];
  vi.spyOn(URL, 'createObjectURL').mockImplementation((file) => {
    const url = `blob:saved-${String(files.size)}`;
    if (file instanceof Blob) {
      files.set(url, file);
    }

    return url;
  });
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    const file = files.get(this.getAttribute('href') ?? '');
    if (file !== undefined) {
      saved.push({ name: this.download, file });
    }
  });

  return saved;
};
