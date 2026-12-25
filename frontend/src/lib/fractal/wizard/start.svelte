<!--
  Where a person starts on a server that is in no network (ADR-20261222-ayn
  rule 3). The server above has to let servers connect before another one can
  join it, so its card comes first and says so.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Button, Card, CardContent } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';

  const { onAccept, onJoin }: { onAccept?: () => void; onJoin?: () => void } =
    $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard';

  const choices = $derived([
    { id: 'above', act: onAccept, label: t(`${KEY}.accept.title`) },
    { id: 'below', act: onJoin, label: t(`${KEY}.join.title`) },
  ] as const);
</script>

<section class="@container/start flex flex-col gap-4">
  <header class="flex flex-col gap-1">
    <h2 class="text-xl font-semibold">{t(`${KEY}.start.title`)}</h2>
    <p class="text-sm text-muted-foreground">{t(`${KEY}.start.lead`)}</p>
  </header>
  <div class="grid gap-4 @2xl/start:grid-cols-2">
    {#each choices as { id, act, label } (id)}
      {#if act !== undefined}
        <Card>
          <CardContent class="flex h-full flex-col gap-4">
            <div class="flex flex-1 flex-col gap-1">
              <h3 class="text-base font-semibold">
                {t(`${KEY}.start.${id}.title`)}
              </h3>
              <p class="text-sm text-muted-foreground">
                {t(`${KEY}.start.${id}.note`)}
              </p>
            </div>
            <div>
              <Button
                variant={id === 'above' ? 'default' : 'secondary'}
                onclick={act}
              >
                {label}
              </Button>
            </div>
          </CardContent>
        </Card>
      {/if}
    {/each}
  </div>
</section>
