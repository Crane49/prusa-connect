<!--
  What the Fractal extension asks for, before the wizard installs it
  (ADR-20261222-ayn rule 24). The install grants all of it, so the list leaves
  nothing out: a request with no words here gets those of the extensions page.
-->
<script lang="ts">
  import type { LinkProcedure } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';

  import { requestLineOf } from '../../extensions/request-line';
  import { listRequests, type ModuleRequest } from '../../extensions/requests';
  import { APP_NAMESPACE } from '../../i18n';

  const { install }: { install: NonNullable<LinkProcedure['install']> } =
    $props();

  const uid = $props.id();
  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.install';

  const PERMISSIONS = ['observe', 'operate', 'read_storage'];
  const FILES = 'files';

  const lineOf = (request: ModuleRequest): string => {
    if (
      request.kind === 'permission' &&
      PERMISSIONS.includes(request.permission)
    ) {
      return t(`${KEY}.${request.permission}`);
    }
    if (request.kind === 'listen' && request.name === FILES) {
      return t(`${KEY}.files`, {
        network: request.network.toUpperCase(),
        port: String(request.port),
      });
    }
    if (request.kind === 'data') return t(`${KEY}.data`);

    return requestLineOf(request, 'fractal');
  };
</script>

<section aria-labelledby="{uid}-title" class="flex flex-col gap-2 text-sm">
  <h3 id="{uid}-title" class="font-medium">
    {t(`${KEY}.title`, { version: install.version })}
  </h3>
  <p>{t(`${KEY}.lead`)}</p>
  <ul class="list-disc ps-5">
    {#each listRequests(install.requests) as request, at (at)}
      <li>{lineOf(request)}</li>
    {/each}
  </ul>
</section>
