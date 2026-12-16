import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import path from 'node:path';

const rendererRoot = path.resolve(import.meta.dirname, 'src/renderer');

export default defineConfig({
  root: rendererRoot,
  base: './',
  plugins: [react()],
  build: {
    outDir: path.resolve(import.meta.dirname, 'dist/renderer'),
    emptyOutDir: true,
    rollupOptions: {
      input: {
        main: path.resolve(rendererRoot, 'index.html'),
        bar: path.resolve(rendererRoot, 'bar.html'),
        overlay: path.resolve(rendererRoot, 'overlay.html'),
        pill: path.resolve(rendererRoot, 'pill.html'),
        onboarding: path.resolve(rendererRoot, 'onboarding.html'),
      },
    },
  },
});
