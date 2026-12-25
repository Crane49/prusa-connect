<!-- Every step, fault and end of letting other servers connect. -->
<script module lang="ts">
  import type { LinkInstance, LinkNode } from '@prusa/connect-ui/data';
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import WizardStory from '../../../../test/story/fractal-wizard.svelte';
  import {
    acceptedLinkOf,
    IN_A_DAY,
    INSTALL,
    nodeOf,
    setupLinkOf,
  } from '../../../test/fractal-samples';
  import { json, problem } from '../../../test/stub';
  import type { AcceptFlow } from './accept-flow.svelte';
  import AcceptWizard from './accept-wizard.svelte';
  import type { EncryptionChoice } from './encryption';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Accept Wizard',
    component: AcceptWizard,
  });

  const accepted = json(200, acceptedLinkOf());
  const installs = json(200, {
    ...acceptedLinkOf(true),
    procedure: { ...acceptedLinkOf(true).procedure, install: INSTALL },
  });
  const inContainer = json(200, acceptedLinkOf(true));
  const forever = () => new Promise<Response>(() => undefined);

  const usesNow = (tls: EncryptionChoice) =>
    setupLinkOf({ address: 'hq.example.com', tls }, { accepting: true });
  const choose =
    (choice: EncryptionChoice) =>
    ({ accept }: { accept: AcceptFlow }): Promise<void> => {
      accept.change();
      accept.draft.encryption.choice = choice;

      return Promise.resolve();
    };
  const change = ({ accept }: { accept: AcceptFlow }): Promise<void> => {
    accept.change();

    return Promise.resolve();
  };
  const above = (...nodes: LinkNode[]): LinkInstance => ({
    ...acceptedLinkOf(),
    enrolment: 'explicit',
    nodes,
  });
  const zlin = nodeOf('zlin', {
    admission: 'pending',
    alive: false,
    expires_at: IN_A_DAY,
  });
  const step = async ({ accept }: { accept: AcceptFlow }) => {
    await accept.next();
  };
  const replaceEncryption = async (flows: { accept: AcceptFlow }) => {
    await choose('off')(flows);
    flows.accept.draft.encryption.cleartextAccepted = true;
    await step(flows);
  };
  const finish = async ({ accept }: { accept: AcceptFlow }) => {
    accept.change();
    await accept.next();
    await accept.next();
  };
</script>

<Story name="Address" asChild>
  <WizardStory act="accept" answer={accepted} />
</Story>

<Story name="Own Certificate Files" asChild>
  <WizardStory
    act="accept"
    link={acceptedLinkOf()}
    answer={accepted}
    walk={choose('files')}
  />
</Story>

<Story name="Own Certificate Files In Use" asChild>
  <WizardStory
    act="accept"
    link={usesNow('files')}
    answer={accepted}
    walk={change}
  />
</Story>

<Story name="No Encryption In Use" asChild>
  <WizardStory
    act="accept"
    link={usesNow('off')}
    answer={accepted}
    walk={change}
  />
</Story>

<Story name="No Encryption" asChild>
  <WizardStory act="accept" answer={accepted} walk={choose('off')} />
</Story>

<!-- The server accepts others already, so it keeps what it has. -->
<Story name="Address Of A Set Up Server" asChild>
  <WizardStory act="accept" link={above()} answer={accepted} walk={change} />
</Story>

<Story name="Checked With A New Encryption" asChild>
  <WizardStory
    act="accept"
    link={above()}
    answer={accepted}
    walk={replaceEncryption}
  />
</Story>

<Story name="Checking" asChild>
  <WizardStory act="accept" answer={forever} walk={step} />
</Story>

<Story name="Checked" asChild>
  <WizardStory
    act="accept"
    link={setupLinkOf()}
    answer={accepted}
    walk={step}
  />
</Story>

<!-- The server has no extension yet, and runs in a container. -->
<Story name="Checked Before The Install" asChild>
  <WizardStory act="accept" answer={installs} walk={step} />
</Story>

<Story name="Connect A Server" asChild>
  <WizardStory act="accept" answer={accepted} walk={finish} />
</Story>

<Story name="Connect A Server In A Container" asChild>
  <WizardStory act="accept" answer={inContainer} walk={finish} />
</Story>

<!-- A server that is set up opens on what to hand out. -->
<Story name="Connect A Server Without A Fingerprint" asChild>
  <WizardStory act="accept" link={usesNow('files')} answer={accepted} />
</Story>

<Story name="Waiting For The First Server" asChild>
  <WizardStory act="accept" link={above()} answer={accepted} walk={step} />
</Story>

<Story name="A Server Asks" asChild>
  <WizardStory act="accept" link={above(zlin)} answer={accepted} />
</Story>

<Story name="Two Servers Ask" asChild>
  <WizardStory
    act="accept"
    link={above(zlin, { ...zlin, id: 'ostrava' })}
    answer={accepted}
  />
</Story>

<!-- Somebody chose over the API that a new server needs no approval. -->
<Story name="Servers Connect By Themselves" asChild>
  <WizardStory
    act="accept"
    link={{ ...above(), enrolment: 'inherit' }}
    answer={accepted}
    walk={step}
  />
</Story>

<Story name="Declared In A File" asChild>
  <WizardStory
    act="accept"
    answer={problem(409, 'core.resource/LINK_DECLARED_IN_FILE', {
      file: '/etc/prusa/prusa-connect.yaml',
    })}
    walk={step}
  />
</Story>

<Story name="No Extension To Install" asChild>
  <WizardStory
    act="accept"
    answer={problem(400, 'core.validation/MODULE_NOT_OFFERED', {})}
    walk={step}
  />
</Story>

<Story name="Encryption In Use" asChild>
  <WizardStory
    act="accept"
    link={above()}
    answer={problem(409, 'core.resource/LINK_ENCRYPTION_IN_USE', {
      servers: 'lab, workshop',
    })}
    walk={replaceEncryption}
  />
</Story>

<Story name="Data Elsewhere" asChild>
  <WizardStory
    act="accept"
    answer={problem(409, 'core.resource/LINK_DATA_ELSEWHERE', {
      folder: '/var/lib/prusa/module-data/fractal',
    })}
    walk={step}
  />
</Story>

<!-- The answer to the real call got lost, and the server may be at work. -->
<Story name="Answer Lost" asChild>
  <WizardStory
    act="accept"
    link={above()}
    answer={({ query }) =>
      query === 'dry_run=true'
        ? accepted
        : Promise.reject(new TypeError('the connection was cut'))}
    walk={finish}
  />
</Story>

<Story name="Not Answering" asChild>
  <WizardStory
    act="accept"
    answer={problem(502, 'core.internal/LINK_NOT_ANSWERING')}
    walk={step}
  />
</Story>
