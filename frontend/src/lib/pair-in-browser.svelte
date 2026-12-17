<!--
  What an app's embedded pairing page shows a person who is not signed in. A
  provider's sign-in cannot finish in an app's web view, so the page sends the
  person to the system browser, where they sign in and approve the pairing.
  The link opens there through the host bridge, which hands every
  `target="_blank"` link to the system.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Button, EmptyState } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from './i18n';
  import { PATHS } from './routes';

  let { code, origin }: { code: string; origin: string } = $props();

  const t = translateFor(APP_NAMESPACE);

  const href = $derived(
    code === ''
      ? `${origin}${PATHS.pair}`
      : `${origin}${PATHS.pair}?${new URLSearchParams({ code })}`,
  );
</script>

<div data-part="pair-in-browser">
  <EmptyState
    headingLevel="h1"
    heading={t('app.pairInBrowser.heading')}
    description={t('app.pairInBrowser.note')}
  >
    {#snippet action()}
      <div class="flex flex-col items-center gap-3">
        {#if code !== ''}
          <p class="font-mono text-base tracking-wider" data-part="pair-code">
            {code}
          </p>
        {/if}
        <Button>
          {#snippet child({ props })}
            <a {...props} {href} target="_blank" rel="noopener">
              {t('app.pairInBrowser.open')}
            </a>
          {/snippet}
        </Button>
      </div>
    {/snippet}
  </EmptyState>
</div>
