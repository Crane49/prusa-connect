/**
 * What the wizard does for the page. An action that is left out has no button,
 * so the page never shows one with nothing behind it.
 */
export interface NetworkActions {
  /** Connects this server under another one (ADR-20261222-ayn rule 3). */
  readonly onJoin?: () => void;
  /** Lets other servers connect under this one (rule 3). */
  readonly onAccept?: () => void;
  /** Opens the settings the other servers connect with (rule 20). */
  readonly onChangeSettings?: () => void;
  /** Connects again under another name, once the server above refuses this one. */
  readonly onChangeName?: () => void;
  /** Disconnects this server from the server above, or takes the request back (rule 20). */
  readonly onDisconnect?: () => void;
  /** Changes what the server above may do here (rule 20). */
  readonly onChangeAccess?: () => void;
}
