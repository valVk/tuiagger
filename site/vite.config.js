import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// GitHub Pages serves a project site under /<repository>/. The workflow sets
// BASE_PATH from the repository name; locally the site is served at /.
export default defineConfig({
  base: process.env.BASE_PATH || '/',
  plugins: [vue(), tailwindcss()],
  server: {
    fs: { allow: ['..'] },
  },
})
