<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import SettingsBackupsScreen from './settings-backups-screen.svelte';
  import { maintenanceSource } from './story-source';

  const { Story } = defineMeta({
    title: 'Parts/Screen components/Settings Backups',
    component: SettingsBackupsScreen,
  });
</script>

<Story name="Empty" asChild>
  <SettingsBackupsScreen source={maintenanceSource()} />
</Story>

<Story name="With Backup" asChild>
  <SettingsBackupsScreen
    source={maintenanceSource({
      backups: [
        {
          created_at: '2026-10-26T12:00:00Z',
          files: [],
          format: 1,
          from_version: '1.2.0',
          id: 'backup-20261026T120000Z',
        },
      ],
    })}
  />
</Story>

<Story name="Creating" asChild>
  <SettingsBackupsScreen source={maintenanceSource({ busy: 'backup' })} />
</Story>

<Story name="Created" asChild>
  <SettingsBackupsScreen
    source={maintenanceSource({
      madeBackup: '20261217T080000Z-1.2.0',
      backups: [
        {
          created_at: '2026-12-17T08:00:00Z',
          files: [],
          format: 1,
          from_version: '1.2.0',
          id: '20261217T080000Z-1.2.0',
        },
      ],
    })}
  />
</Story>

<Story name="Failed" asChild>
  <SettingsBackupsScreen
    source={maintenanceSource({
      backupRefusal: {
        code: 'core.internal/UNEXPECTED',
        message: 'create a backup',
        params: {},
        status: 500,
        traceId: '4bf92f3577b34da6a3ce929d0e0e4736',
      },
    })}
  />
</Story>
