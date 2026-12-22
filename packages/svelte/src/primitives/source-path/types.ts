import type { ClassValue } from 'svelte/elements';

export interface SourcePathProps {
  /**
   * The servers from this one down to the one that holds the printer, this
   * server's own name left out. Empty or absent draws nothing: a printer of
   * this server carries no path.
   */
  path: readonly string[] | null | undefined;
  class?: ClassValue | undefined;
}
