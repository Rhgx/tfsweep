// A worker, because browsers throttle background-tab timers to about once a minute.
const HEARTBEAT_MS = 4000;

function beat() {
  fetch('/api/heartbeat', { method: 'POST', credentials: 'same-origin' }).then(
    (res) => postMessage(res.ok),
    () => postMessage(false),
  );
}

beat();
setInterval(beat, HEARTBEAT_MS);
