import react from '@vitejs/plugin-react';
import { defineConfig, loadEnv } from 'vite';

// `pnpm dev` serves the page with hot reload and passes /api on to the Go dev server, started with
//
//   go run ./internal/ui/devserver -addr 127.0.0.1:8765 -token dev
//
// The Go server only answers requests for its own Host that carry its token cookie, so the proxy sets
// both. TFSWEEP_DEV_ADDR and TFSWEEP_DEV_TOKEN name another address or token.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', 'TFSWEEP_');
  const addr = env.TFSWEEP_DEV_ADDR ?? '127.0.0.1:8765';
  const token = env.TFSWEEP_DEV_TOKEN ?? 'dev';
  const port = addr.slice(addr.lastIndexOf(':') + 1);

  return {
    plugins: [react()],
    build: {
      outDir: 'dist',
      emptyOutDir: true,
    },
    server: {
      host: '127.0.0.1',
      port: 5173,
      strictPort: true,
      proxy: {
        '/api': {
          target: `http://${addr}`,
          changeOrigin: true,
          headers: { Cookie: `tfsweep_${port}=${token}` },
        },
      },
    },
  };
});
