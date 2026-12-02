<script lang="ts">
  import {
    Button,
    Label,
    Popover,
    PopoverTrigger,
    PopoverContent,
    Slider,
  } from '@prusa/connect-ui/primitives';
  import Volume2Icon from '@lucide/svelte/icons/volume-2';
  import type { PairedCamera } from './api';
  import { held } from './held';

  let { paired, controls }: { paired: PairedCamera; controls: boolean } =
    $props();
  const { store, t, namespace } = held();
  // What the person is dragging to, until the camera's answer is read back.
  // A refresh during the drag replaces `paired` and must not move the thumb.
  let editing = $state<number | undefined>();
  const draft = $derived(editing ?? paired.status?.volume ?? 50);
  const commit = async (volume: number): Promise<void> => {
    await store.control(paired.name, { volume });
    editing = undefined;
  };
</script>

<Popover
  onOpenChange={async (open) => {
    if (open && document.fullscreenElement !== null)
      await document.exitFullscreen();
  }}
>
  <PopoverTrigger>
    {#snippet child({ props })}
      <Button
        {...props}
        variant="secondary"
        size="icon-lg"
        class="min-h-touch-target min-w-touch-target camera-glass"
        data-part="camera-speaker"
        label={t('buddy3d.volume')}
        disabled={!controls}
      >
        <Volume2Icon class="size-5" aria-hidden="true" />
      </Button>
    {/snippet}
  </PopoverTrigger>
  <PopoverContent
    side="top"
    align="start"
    class="max-h-(--bits-popover-content-available-height) w-72 overflow-y-auto camera-glass"
  >
    <div data-module={namespace} class="flex flex-col gap-4">
      <Label class="font-medium">{t('buddy3d.volume')}</Label>
      <div class="flex min-h-touch-target items-center gap-3">
        <Slider
          type="single"
          value={draft}
          min={5}
          max={100}
          step={5}
          class="min-h-touch-target min-w-24 flex-1"
          aria-label={t('buddy3d.volume')}
          disabled={!controls || store.busy}
          onValueChange={(value: number) => (editing = value)}
          onValueCommit={(value: number) => void commit(value)}
        />
        <span class="w-10 text-end text-sm tabular-nums">{draft}%</span>
      </div>
      <p class="text-xs text-muted-foreground">
        {t('buddy3d.muteUnavailable')}
      </p>
    </div>
  </PopoverContent>
</Popover>
