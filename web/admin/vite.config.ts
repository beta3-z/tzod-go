import solid from '@solidjs/vite-plugin';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  base: './',
  plugins: [solid()],
  build: { assetsInlineLimit: 0, modulePreload: false },
  test: { environment: 'jsdom' },
});
