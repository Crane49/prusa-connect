<!-- The one act on this tab that cannot be taken back. -->
<script lang="ts">
  import { describeFault, t } from '../../../i18n';
  import {
    Button,
    Card,
    CardContent,
    CardHeader,
    CardTitle,
    ConfirmDialog,
    FaultAlert,
    sourcePathText,
  } from '../../../primitives';
  import type { PrinterAdministration } from './types';

  let {
    name,
    administration,
    removable,
    source,
    onRemoved,
  }: {
    name: string;
    administration: PrinterAdministration;
    /** False where the server refuses the removal: the zone says why it offers none. */
    removable: boolean;
    /** The servers down to the one that holds a printer of a server below. */
    source?: readonly string[] | undefined;
    onRemoved?: (() => void) | undefined;
  } = $props();

  const pending = $derived(administration.pending('retire'));
  const fault = $derived(
    administration.failed === 'retire' && administration.error !== undefined
      ? describeFault(administration.error)
      : undefined,
  );

  // The page moves on only once the server has retired the printer.
  const remove = async (): Promise<void> => {
    if (await administration.retire()) onRemoved?.();
  };
</script>

{#snippet removeTrigger({ props }: { props: Record<string, unknown> })}
  <Button
    {...props}
    variant="destructive"
    class="self-start"
    disabled={pending}
    aria-busy={pending}
  >
    {t('printerDetailInfo.danger.action')}
  </Button>
{/snippet}

<Card class="border-s-4 border-s-state-fault-edge">
  <CardHeader>
    <CardTitle
      ><h2 class="contents">
        {t('printerDetailInfo.danger.heading')}
      </h2></CardTitle
    >
  </CardHeader>
  <CardContent class="flex flex-col items-start gap-4">
    {#if removable}
      <p class="text-sm text-muted-foreground">
        {source === undefined
          ? t('printerDetailInfo.danger.explain', { name })
          : t('printerDetailInfo.danger.sourcedExplain', {
              name,
              path: sourcePathText(source),
            })}
      </p>
      <FaultAlert {fault} />
      <!-- The title names the printer. -->
      <ConfirmDialog
        trigger={removeTrigger}
        title={t('printerDetailInfo.danger.title', { name })}
        description={source === undefined
          ? t('printerDetailInfo.danger.detail', { name })
          : t('printerDetailInfo.danger.sourcedDetail', {
              name,
              path: sourcePathText(source),
            })}
        confirmLabel={t('printerDetailInfo.danger.confirm')}
        onConfirm={() => {
          void remove();
        }}
      />
    {:else if source !== undefined}
      <p class="text-sm text-muted-foreground">
        {t('printerDetailInfo.danger.sourced', {
          path: sourcePathText(source),
        })}
      </p>
    {:else}
      <p class="text-sm text-muted-foreground">
        {t('printerDetailInfo.danger.resident', { name })}
      </p>
    {/if}
  </CardContent>
</Card>
