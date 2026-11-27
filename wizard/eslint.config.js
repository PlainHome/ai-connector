import js from '@eslint/js'
import globals from 'globals'
import react from 'eslint-plugin-react'
import reactHooks from 'eslint-plugin-react-hooks'
import reactRefresh from 'eslint-plugin-react-refresh'
import tseslint from 'typescript-eslint'
import { defineConfig, globalIgnores } from 'eslint/config'

export default defineConfig([
  globalIgnores(['dist', '../internal/webui/dist']),
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.recommended,
      reactHooks.configs.flat.recommended,
      reactRefresh.configs.vite,
    ],
    languageOptions: {
      ecmaVersion: 2020,
      globals: globals.browser,
    },
  },
  {
    // User-facing text lives in the catalogue, never in JSX. Only punctuation
    // and whitespace may appear as literal text.
    files: ['src/**/*.tsx'],
    plugins: { react },
    settings: { react: { version: '19.3' } },
    rules: {
      'react/jsx-no-literals': ['error', {
        noStrings: false,
        allowedStrings: ['(', ')', ':', ',', '.', '-', '/', '·', '…', '&nbsp;'],
        ignoreProps: true,
      }],
    },
  },
  {
    files: ['eslint.config.js', 'vite.config.ts', 'dev/**/*.ts'],
    languageOptions: {
      globals: globals.node,
    },
  },
])
