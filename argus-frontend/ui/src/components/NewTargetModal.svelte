<script lang="ts">
  import { onMount } from 'svelte';
  import Modal from './Modal.svelte';
  import { api, errorMessage } from '../lib/api';
  import { navigate } from '../lib/router.svelte';
  import { store } from '../lib/store.svelte';

  let { onClose }: { onClose: () => void } = $props();

  let name = $state('');
  let source = $state('');
  let nameError = $state('');
  let urlError = $state('');
  let formError = $state('');
  let creating = $state(false);
  let nameInput: HTMLInputElement | undefined = $state();

  onMount(() => {
    nameInput?.focus();
  });

  function validate(): boolean {
    nameError = '';
    urlError = '';
    formError = '';
    if (!name.trim()) nameError = 'Name is required';
    let ok = true;
    const value = source.trim();
    if (!value) {
      urlError = 'URL is required';
      ok = false;
    } else {
      try {
        const u = new URL(value);
        if (u.protocol !== 'http:' && u.protocol !== 'https:') {
          urlError = 'URL must be an absolute http:// or https:// address';
          ok = false;
        }
      } catch {
        urlError = 'URL must be an absolute http:// or https:// address';
        ok = false;
      }
    }
    if (nameError) ok = false;
    return ok;
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (creating) return;
    if (!validate()) return;
    creating = true;
    const targetName = name.trim();
    try {
      await api.createTarget(targetName, source.trim());
      const interval = store.settings?.probe_interval_s;
      store.addNotice({
        key: `target-added-${targetName}`,
        tone: 'green',
        title: 'Target added',
        sub: `${targetName} · first check within ${interval ?? 60} s`,
        actionLabel: 'Open',
        href: `/uptime/${encodeURIComponent(targetName)}`,
        ttlMs: 4000,
      });
      store.emit({ type: 'target', data: { op: 'created', name: targetName } });
      await store.refreshNow();
      navigate(`/uptime/${encodeURIComponent(targetName)}`);
      onClose();
    } catch (error) {
      formError = errorMessage(error);
    } finally {
      creating = false;
    }
  }
</script>

<Modal title="New target" {onClose}>
  <form class="form" onsubmit={submit} novalidate>
    <p class="modal__text muted">Argus probes the URL with HTTP GET every check interval. A new target shows — until its first check.</p>
    <label class="field">
      <span class="field__label">Name</span>
      <input
        class="input"
        class:has-error={Boolean(nameError)}
        type="text"
        placeholder="minio"
        autocomplete="off"
        bind:value={name}
        bind:this={nameInput}
        aria-invalid={Boolean(nameError)}
        oninput={() => (nameError = '')}
      />
      {#if nameError}<span class="field__error">{nameError}</span>{/if}
    </label>
    <label class="field">
      <span class="field__label">URL</span>
      <input
        class="input mono"
        class:has-error={Boolean(urlError)}
        type="text"
        placeholder="https://example.com/health"
        autocomplete="off"
        spellcheck="false"
        bind:value={source}
        aria-invalid={Boolean(urlError)}
        oninput={() => (urlError = '')}
      />
      {#if urlError}<span class="field__error">{urlError}</span>{/if}
    </label>
    {#if formError}
      <div class="form__error" role="alert">{formError}</div>
    {/if}
    <div class="modal__actions">
      <button type="button" class="btn btn--ghost" disabled={creating} onclick={onClose}>Cancel</button>
      <button type="submit" class="btn btn--primary" disabled={creating}>{creating ? 'Adding…' : 'Add target'}</button>
    </div>
  </form>
</Modal>
