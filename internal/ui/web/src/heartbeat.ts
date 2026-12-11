const HEARTBEAT_MS = 4000; // as in heartbeat.worker.ts

export function startHeartbeat(onAlive: (alive: boolean) => void): () => void {
  try {
    const worker = new Worker(new URL('./heartbeat.worker.ts', import.meta.url), { type: 'module' });
    worker.onmessage = (e: MessageEvent<boolean>) => onAlive(e.data);
    return () => worker.terminate();
  } catch {
    // No worker: beat from the page, which is throttled in a background tab.
    const beat = () => {
      fetch('/api/heartbeat', { method: 'POST', credentials: 'same-origin' }).then(
        (res) => onAlive(res.ok),
        () => onAlive(false),
      );
    };
    beat();
    const timer = setInterval(beat, HEARTBEAT_MS);
    return () => clearInterval(timer);
  }
}
