// The settings of each printer connection, for the Connections tab. The
// settings are the server's, and a change is shown once the server stored it.
// A stored change takes effect at the next restart (ADR-20261221-rzv).
import { type DataFault, faultOf } from './fault';
import {
  type ConnectorSettingsClient,
  type ConnectorSettingsPage,
  type ConnectorSettingsRow,
  readConnectorSettings,
  writeConnectorSettings,
} from './services/connector-settings';

/** A shared store, so a class (svelte-5.md). */
export class ConnectorSettings {
  readonly #client: ConnectorSettingsClient;

  #rows = $state.raw<readonly ConnectorSettingsRow[] | undefined>(undefined);
  // The overlay version the rows were read with, which a write quotes.
  #version = '';
  #saving = $state<string | undefined>(undefined);
  #faultFor = $state<string | undefined>(undefined);
  #fault = $state<DataFault | undefined>(undefined);
  #loadError = $state<DataFault | undefined>(undefined);
  #flight: Promise<void> | undefined;
  #resets = 0;
  #writes = 0;

  constructor(client: ConnectorSettingsClient) {
    this.#client = client;
  }

  /** Every declared connector. Empty until the first answer. */
  get rows(): readonly ConnectorSettingsRow[] {
    return this.#rows ?? [];
  }

  /** True once a read has answered. */
  get loaded(): boolean {
    return this.#rows !== undefined;
  }

  /** The connector whose settings are on their way to the server. */
  get saving(): string | undefined {
    return this.#saving;
  }

  /** The connector the last refused save was for. */
  get faultFor(): string | undefined {
    return this.#faultFor;
  }

  /** Why the last save was refused. */
  get fault(): DataFault | undefined {
    return this.#fault;
  }

  /** The last save was refused because the settings changed since the read. */
  get conflict(): boolean {
    return this.#fault?.status === 412;
  }

  /** Why the last read failed. */
  get loadError(): DataFault | undefined {
    return this.#loadError;
  }

  /** True when any connection waits for a restart to use its settings. */
  get restartNeeded(): boolean {
    return this.rows.some((row) => row.restart_needed);
  }

  /** A second call while one read is in flight is given that read. */
  load(): Promise<void> {
    if (this.#flight) return this.#flight;

    const flight = this.#read().finally(() => {
      if (this.#flight === flight) this.#flight = undefined;
    });
    this.#flight = flight;

    return flight;
  }

  /** Forgets the settings, when the person signed in changes. */
  reset(): void {
    this.#resets += 1;
    this.#flight = undefined;
    this.#rows = undefined;
    this.#version = '';
    this.#saving = undefined;
    this.#faultFor = undefined;
    this.#fault = undefined;
    this.#loadError = undefined;
  }

  /**
   * Stores one connector's settings. True when the server stored them. A
   * refusal may be a version another person used up, so the settings are read
   * again and show what the server holds.
   */
  async save(
    name: string,
    settings: Record<string, unknown>,
  ): Promise<boolean> {
    if (this.#saving !== undefined) return false;

    const resets = this.#resets;
    this.#writes += 1;
    this.#saving = name;
    this.#faultFor = undefined;
    this.#fault = undefined;
    try {
      const answer = await writeConnectorSettings(
        this.#client,
        name,
        settings,
        this.#version,
      );
      if (resets === this.#resets) this.#keep(answer);

      return true;
    } catch (thrown) {
      if (resets !== this.#resets) return false;
      const fault = faultOf(thrown);
      this.#flight = undefined;
      await this.load();
      this.#faultFor = name;
      this.#fault = fault;

      return false;
    } finally {
      if (resets === this.#resets) this.#saving = undefined;
    }
  }

  #keep(answer: ConnectorSettingsPage): void {
    this.#rows = answer.items ?? [];
    this.#version = answer.version;
  }

  async #read(): Promise<void> {
    const resets = this.#resets;
    const writes = this.#writes;
    try {
      const answer = await readConnectorSettings(this.#client);
      if (resets !== this.#resets || writes !== this.#writes) return;
      this.#keep(answer);
      this.#loadError = undefined;
    } catch (thrown) {
      if (resets === this.#resets) this.#loadError = faultOf(thrown);
    }
  }
}
