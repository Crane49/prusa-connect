<!-- When a server lets its encryption be replaced (ADR-20261222-ayn rule 25). -->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.encryption.changes';
</script>

<Alert variant="warning">
  <AlertTitle>{t(`${KEY}.title`)}</AlertTitle>
  <AlertDescription>{t(KEY)}</AlertDescription>
</Alert>
