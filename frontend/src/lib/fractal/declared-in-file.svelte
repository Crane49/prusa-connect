<!--
  Says that a configuration file declares the Fractal network of this server
  (ADR-20261222-ayn rule 30), and what to do in that file. No operation of the
  page works on such a server.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    KeyValueList,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../i18n';

  const { file, enabled }: { file: string; enabled: boolean } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  // The key a person looks for in the file, so it has no translation.
  const BLOCK = 'resources.link.fractal';
</script>

<Alert variant={enabled ? 'default' : 'warning'}>
  <AlertTitle>{t(`${KEY}.wizard.fault.declaredInFile.title`)}</AlertTitle>
  <AlertDescription>
    {t(enabled ? `${KEY}.inFile.on` : `${KEY}.inFile.off`)}
    <KeyValueList
      class="w-full py-1"
      rows={[
        {
          id: 'file',
          label: t(`${KEY}.wizard.fault.file`),
          value: file,
          mono: true,
          wrap: true,
          copyable: true,
        },
        {
          id: 'block',
          label: t(`${KEY}.inFile.block`),
          value: BLOCK,
          mono: true,
          wrap: true,
        },
      ]}
    />
  </AlertDescription>
</Alert>
