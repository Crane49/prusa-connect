<script lang="ts">
  import ClockIcon from '@lucide/svelte/icons/clock';

  import {
    PAIRING_NEEDED_FAULT,
    UPGRADE_SERVER_LIMITED_FAULT,
  } from '../../data';
  import {
    describeFault,
    formatBytes,
    formatDateTime,
    formatDuration,
    t,
  } from '../../i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Badge,
    Button,
    Collapsible,
    CollapsibleContent,
    CollapsibleTrigger,
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
    FaultAlert,
    Separator,
    SettingsPane,
    Skeleton,
  } from '../../primitives';
  import { PortalPairingWizard } from '../portal-pairing';
  import type { UpgradeRelease } from '../../data';
  import type { MaintenanceSource } from './types';

  let { source }: { source: MaintenanceSource } = $props();

  // The clock the wait is counted on. It ticks only while the update server
  // asks this server to wait.
  let now = $state(Date.now());

  const working = $derived(source.busy !== undefined);
  // The server stages nothing while an update is under way. Its release is
  // marked as staged and the others wait until it is finished.
  const underWay = $derived(
    source.upgrade !== undefined &&
      !['committed', 'rolled-back', 'failed-before-swap'].includes(
        source.upgrade.state,
      ),
  );
  const limited = $derived(
    source.releaseError?.code === UPGRADE_SERVER_LIMITED_FAULT,
  );
  const waitSeconds = $derived(
    source.releaseRetryAt === undefined
      ? 0
      : Math.max(0, Math.ceil((source.releaseRetryAt - now) / 1000)),
  );
  // formatDuration drops the seconds of a longer wait. Rounding up to the
  // minute keeps the shown time from ending before the real one.
  const shownWait = $derived(
    waitSeconds < 60 ? waitSeconds : Math.ceil(waitSeconds / 60) * 60,
  );
  // The pairing panel above already says what to do, so the release list
  // only points at it instead of repeating the refusal.
  const unpaired = $derived(
    source.releaseError?.code === PAIRING_NEEDED_FAULT &&
      source.portal !== undefined,
  );
  // Notes can run long, so a release shows a button and the notes open in
  // a dialog. One dialog serves every release.
  let notesOf = $state<UpgradeRelease>();
  const headingId = $props.id();
  // Where the releases come from: the Beta Portal while this server is
  // paired with it and a pairing moves the updates there, GitHub otherwise.
  // The version names the repository; the pairing state is followed live.
  const releaseSource = $derived.by(() => {
    const version = source.version;
    if (version?.update_repository === undefined) {
      return {
        kind: 'unknown',
        title: t('settingsMaintenance.source.title'),
        body: t('settingsMaintenance.releases.description'),
      } as const;
    }
    if (
      version.update_portal === true &&
      source.portal?.status?.state === 'paired'
    ) {
      return {
        kind: 'portal',
        title: t('settingsMaintenance.source.portal.title'),
        body: t('settingsMaintenance.source.portal.body'),
        badge: t('settingsMaintenance.source.portal.badge'),
      } as const;
    }

    return {
      kind: 'github',
      title: t('settingsMaintenance.source.github.title'),
      body: t('settingsMaintenance.source.github.body', {
        repository: version.update_repository,
      }),
      badge: t('settingsMaintenance.source.github.badge'),
    } as const;
  });
  const releaseFault = $derived(
    source.releaseError === undefined || limited || unpaired
      ? undefined
      : describeFault(source.releaseError),
  );

  $effect(() => {
    const until = source.releaseRetryAt;
    if (until === undefined) return;
    now = Date.now();
    const timer = setInterval(() => {
      now = Date.now();
      if (now >= until) clearInterval(timer);
    }, 1000);

    return () => {
      clearInterval(timer);
    };
  });
</script>

<SettingsPane class="w-full" title={t('settingsMaintenance.online.heading')}>
  <div
    class="flex flex-col gap-section-gap p-panel-padding-mobile @lg/pane:p-panel-padding"
  >
    <section
      class="flex flex-col gap-section-gap"
      aria-labelledby={headingId}
      data-part="release-source"
      data-source={releaseSource.kind}
    >
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 id={headingId} class="text-body font-medium">
            {releaseSource.title}
          </h3>
          <p class="text-caption text-muted-foreground">{releaseSource.body}</p>
        </div>
        {#if releaseSource.kind !== 'unknown'}
          <Badge variant={releaseSource.kind === 'portal' ? 'info' : 'outline'}>
            {releaseSource.badge}
          </Badge>
        {/if}
      </div>
      {@render releaseList()}
    </section>

    <Separator />

    {#if source.portal === undefined}
      <p class="text-body text-muted-foreground">
        {t('settingsMaintenance.delivery.unavailable')}
      </p>
    {:else}
      <PortalPairingWizard pairing={source.portal} />
    {/if}
  </div>
</SettingsPane>

{#snippet releaseList()}
  {#if source.releaseLoading}
    <div class="flex flex-col gap-2" aria-busy="true">
      <Skeleton class="h-20 w-full" />
      <Skeleton class="h-20 w-full" />
    </div>
  {:else if limited}
    <div class="flex flex-col gap-3" data-part="release-limited">
      <Alert variant="warning">
        <ClockIcon aria-hidden="true" />
        <AlertTitle>{t('settingsMaintenance.releases.limited')}</AlertTitle>
        <AlertDescription>
          {waitSeconds > 0
            ? t('settingsMaintenance.releases.limitedWait', {
                wait: formatDuration(shownWait),
              })
            : t('settingsMaintenance.releases.limitedOver')}
        </AlertDescription>
      </Alert>
      <Button
        class="self-start"
        variant="secondary"
        disabled={working || waitSeconds > 0}
        onclick={() => void source.refreshReleases()}
      >
        {t('settingsMaintenance.releases.retry')}
      </Button>
    </div>
  {:else if unpaired}
    <p class="text-body text-muted-foreground" data-part="release-unpaired">
      {t('settingsMaintenance.releases.unpaired')}
    </p>
  {:else if releaseFault}
    <div class="flex flex-col gap-3">
      <FaultAlert fault={releaseFault} />
      <Button
        class="self-start"
        variant="secondary"
        disabled={working}
        onclick={() => void source.refreshReleases()}
      >
        {t('settingsMaintenance.releases.retry')}
      </Button>
    </div>
  {:else if source.releases.length === 0}
    <p class="text-body text-muted-foreground">
      {t('settingsMaintenance.releases.empty')}
    </p>
  {:else}
    {@const [newest, ...older] = source.releases}
    <div class="flex flex-col gap-3" data-part="releases">
      {#if newest}{@render releaseEntry(newest)}{/if}
      {#if older.length > 0}
        <!-- A staged release among the older ones is shown, not folded away. -->
        <Collapsible
          data-part="older-releases"
          open={underWay &&
            older.some(
              (release) => release.version === source.upgrade?.to_version,
            )}
        >
          <CollapsibleTrigger variant="inline">
            {t('settingsMaintenance.releases.older', { count: older.length })}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <div class="divide-y divide-border pt-3">
              {#each older as release (release.version)}
                <div class="py-3 first:pt-0 last:pb-0">
                  {@render releaseEntry(release)}
                </div>
              {/each}
            </div>
          </CollapsibleContent>
        </Collapsible>
      {/if}
    </div>
  {/if}
{/snippet}

{#snippet releaseEntry(release: UpgradeRelease)}
  <article>
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h3 class="text-body font-medium">{release.name}</h3>
        <p class="text-caption text-muted-foreground">
          {formatDateTime(release.published_at)}
          · {formatBytes(release.binary.size)}
        </p>
      </div>
      <Button
        size="sm"
        disabled={working || underWay}
        onclick={() => void source.stage(release)}
      >
        {underWay && source.upgrade?.to_version === release.version
          ? t('settingsMaintenance.action.staged')
          : t('settingsMaintenance.action.stage')}
      </Button>
    </div>
    {#if release.notes}
      <Button
        class="mt-1"
        variant="link"
        onclick={() => {
          notesOf = release;
        }}
      >
        {t('settingsMaintenance.releases.notes')}
      </Button>
    {/if}
  </article>
{/snippet}

<Dialog
  open={notesOf !== undefined}
  onOpenChange={(next: boolean) => {
    if (!next) notesOf = undefined;
  }}
>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{notesOf?.name}</DialogTitle>
      <DialogDescription>
        {notesOf ? formatDateTime(notesOf.published_at) : ''}
      </DialogDescription>
    </DialogHeader>
    <p
      class="text-body max-h-96 overflow-y-auto whitespace-pre-line"
      data-part="release-notes"
    >
      {notesOf?.notes}
    </p>
  </DialogContent>
</Dialog>
