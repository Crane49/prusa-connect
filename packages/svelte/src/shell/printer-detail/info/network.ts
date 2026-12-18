import {
  NETWORK_HOSTNAME_PATH,
  NETWORK_LAN_IPV4_PATH,
  NETWORK_LAN_MAC_PATH,
  NETWORK_WIFI_IPV4_PATH,
  NETWORK_WIFI_MAC_PATH,
  textAt,
  type Device,
} from '../../../domain';
import { t } from '../../../i18n';
import type { KeyValueRow } from '../../../primitives';
import type { TelemetrySource } from '../types';

/**
 * A reading as a word: the live value first, then the record's. A path the
 * stream removed is absent, and the record's older value does not bring it back.
 */
const textOf = (
  device: Device,
  telemetry: TelemetrySource | undefined,
  path: string,
): string | undefined => {
  const live = telemetry?.value(path);
  if (typeof live === 'string') return live === '' ? undefined : live;
  if (telemetry?.removed?.(path) === true) return undefined;

  return textAt(device, path);
};

/** The interface row's value, from the addresses the printer reported. */
const interfaceOf = (
  lanIp: string | undefined,
  wifiIp: string | undefined,
): string | undefined => {
  if (lanIp !== undefined && wifiIp !== undefined)
    return t('printerDetailInfo.network.both');
  if (lanIp !== undefined) return t('printerDetailInfo.network.ethernet');
  if (wifiIp !== undefined) return t('printerDetailInfo.network.wifi');

  return undefined;
};

/**
 * The rows of the Network card, each only when the printer reported its value.
 * No row at all means the printer reported no network data, and the card is
 * not drawn. The values are the last ones reported, also for a printer that is
 * offline.
 *
 * The interface is read from the IPv4 nodes: an interface with a MAC and no
 * address is known but not connected.
 */
export const networkRows = (
  device: Device,
  telemetry?: TelemetrySource,
): KeyValueRow[] => {
  const lanIp = textOf(device, telemetry, NETWORK_LAN_IPV4_PATH);
  const lanMac = textOf(device, telemetry, NETWORK_LAN_MAC_PATH);
  const wifiIp = textOf(device, telemetry, NETWORK_WIFI_IPV4_PATH);
  const wifiMac = textOf(device, telemetry, NETWORK_WIFI_MAC_PATH);
  const hostname = textOf(device, telemetry, NETWORK_HOSTNAME_PATH);
  const connection = interfaceOf(lanIp, wifiIp);

  const reading = (
    id: string,
    label: string,
    value: string | undefined,
  ): KeyValueRow[] =>
    value === undefined
      ? []
      : [{ id, label, value, mono: true, copyable: true }];

  return [
    ...(connection === undefined
      ? []
      : [
          {
            id: 'interface',
            label: t('printerDetailInfo.network.interface'),
            value: connection,
          },
        ]),
    ...reading(
      'lan-ipv4',
      t('printerDetailInfo.network.ethernetAddress'),
      lanIp,
    ),
    ...reading('lan-mac', t('printerDetailInfo.network.ethernetMac'), lanMac),
    ...reading('wifi-ipv4', t('printerDetailInfo.network.wifiAddress'), wifiIp),
    ...reading('wifi-mac', t('printerDetailInfo.network.wifiMac'), wifiMac),
    ...reading('hostname', t('printerDetailInfo.network.hostname'), hostname),
  ];
};
