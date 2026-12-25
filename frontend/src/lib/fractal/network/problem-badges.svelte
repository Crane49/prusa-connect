<!-- How many connections do not work and how many servers wait. -->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Badge } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import type { NetworkCounts } from './network';

  const { counts }: { counts: NetworkCounts } = $props();

  const t = translateFor(APP_NAMESPACE);
</script>

{#if counts.lost > 0}
  <Badge variant="destructive">
    {t('app.fractal.network.lost', { count: counts.lost })}
  </Badge>
{/if}
{#if counts.refused > 0}
  <Badge variant="destructive">
    {t('app.fractal.network.refused', { count: counts.refused })}
  </Badge>
{/if}
{#if counts.waiting > 0}
  <Badge variant="warning">
    {t('app.fractal.network.waiting', { count: counts.waiting })}
  </Badge>
{/if}
