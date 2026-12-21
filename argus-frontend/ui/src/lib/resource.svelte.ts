import { errorMessage } from './api';

/** A request-backed value that keeps its last good data across refreshes. */
export class Resource<T> {
  data = $state<T | null>(null);
  error = $state<string | null>(null);
  loading = $state(false);
  #ctrl: AbortController | null = null;
  #seq = 0;

  async load(loader: (signal: AbortSignal) => Promise<T>): Promise<void> {
    this.#ctrl?.abort();
    const ctrl = new AbortController();
    this.#ctrl = ctrl;
    const seq = ++this.#seq;
    this.loading = true;
    try {
      const value = await loader(ctrl.signal);
      if (seq !== this.#seq) return;
      this.data = value;
      this.error = null;
    } catch (error) {
      if (seq !== this.#seq) return;
      if ((error as Error)?.name === 'AbortError') return;
      this.error = errorMessage(error);
    } finally {
      if (seq === this.#seq) this.loading = false;
    }
  }

  reset(): void {
    this.#ctrl?.abort();
    this.#seq++;
    this.data = null;
    this.error = null;
    this.loading = false;
  }

  abort(): void {
    this.#ctrl?.abort();
  }
}

export function resource<T>(): Resource<T> {
  return new Resource<T>();
}

/** True after `ms` have passed; resets whenever `condition` becomes false. */
export function delayedFlag(condition: () => boolean, ms = 150): { readonly value: boolean } {
  let value = $state(false);
  $effect(() => {
    if (!condition()) {
      value = false;
      return;
    }
    const timer = setTimeout(() => {
      value = true;
    }, ms);
    return () => {
      clearTimeout(timer);
      value = false;
    };
  });
  return {
    get value() {
      return value;
    },
  };
}
