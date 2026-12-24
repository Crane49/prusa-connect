<!--
  The state of the connection to one server, seen from this one. A connection
  that works has a mark and no badge, so the badges in a long list are the ones
  a person has to read.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Badge, type BadgeProps } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import ConnectionMark from './connection-mark.svelte';
  import type { NetworkServer } from './network';

  const {
    server,
    quiet = false,
    full = false,
  }: {
    server: NetworkServer;
    /** Leaves the word of a working connection to a screen reader. */
    quiet?: boolean;
    /** Says what the state means for the server, where there is room. */
    full?: boolean;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const VARIANTS = {
    lost: 'destructive',
    waiting: 'warning',
    removed: 'secondary',
  } as const satisfies Record<string, BadgeProps['variant']>;
</script>

{#if server.relation === 'self'}
  <Badge variant="secondary">{t(`${KEY}.relation.self`)}</Badge>
{:else if server.state === 'connected'}
  <span class="inline-flex items-center gap-1.5">
    <ConnectionMark state="connected" />
    <span class={['text-sm', quiet && 'sr-only']}>
      {t(`${KEY}.state.connected`)}
    </span>
  </span>
{:else if server.state !== undefined}
  <Badge variant={VARIANTS[server.state]}>
    {t(
      full && server.state === 'removed' && server.relation !== 'above'
        ? `${KEY}.state.removed.full`
        : `${KEY}.state.${server.state}`,
    )}
  </Badge>
{:else if server.relation === 'deeper'}
  <Badge variant="outline" class="border-dashed text-muted-foreground">
    {t(`${KEY}.state.unknown`)}
  </Badge>
{/if}
