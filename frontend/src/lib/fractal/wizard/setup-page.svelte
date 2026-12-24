<!--
  The page around a wizard, at an address of its own (ADR-20261222-ayn rule
  24). The wizard starts from the settings this server has, so it waits until
  they are read, and opens only for a person who may change them.
-->
<script lang="ts">
  import LockIcon from '@lucide/svelte/icons/lock';
  import type { Link } from '@prusa/connect-ui/data';
  import { describeFault, translateFor } from '@prusa/connect-ui/i18n';
  import {
    Button,
    Card,
    CardContent,
    EmptyState,
    FaultAlert,
    ListingSkeleton,
    PageHeader,
    PageTrail,
  } from '@prusa/connect-ui/primitives';
  import type { Snippet } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { PATHS } from '../../routes';
  import DeclaredInFile from '../declared-in-file.svelte';

  const {
    link,
    title,
    children,
  }: { link: Link; title: string; children: Snippet } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard';

  const file = $derived(link.current?.declared_in_file);

  $effect(() => {
    void link.load();
    void link.readAccess();

    return link.listen();
  });
</script>

{#snippet retry()}
  <Button variant="secondary" size="sm" onclick={() => void link.load()}>
    {t('app.fractal.network.retry')}
  </Button>
{/snippet}

<div class="flex flex-col gap-4">
  <PageTrail
    trail={[{ label: t('app.nav.fractal'), href: PATHS.fractal }]}
    page={title}
  />
  <PageHeader {title} />

  {#if file !== undefined}
    <DeclaredInFile {file} enabled={link.enabled} />
  {:else if link.error?.status === 403 || (link.accessRead && !link.access.connect)}
    <Card>
      <CardContent>
        <EmptyState
          icon={LockIcon}
          headingLevel="h2"
          heading={t(`${KEY}.refused.title`)}
          description={t(`${KEY}.refused.note`)}
        />
      </CardContent>
    </Card>
  {:else if !link.loaded && link.error !== undefined}
    <FaultAlert fault={describeFault(link.error)} actions={retry} />
  {:else if !link.loaded || !link.accessRead}
    <ListingSkeleton label={t(`${KEY}.loading`)} rows={4} />
  {:else}
    {@render children()}
  {/if}
</div>
