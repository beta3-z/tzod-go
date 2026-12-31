import js from '@eslint/js';
import solid from 'eslint-plugin-solid/configs/v2-strict';
import { defineConfig, globalIgnores } from 'eslint/config';
import ts from 'typescript-eslint';

export default defineConfig(globalIgnores(['dist', 'storybook-static', 'eslint.config.js']), {
  files: ['**/*.{ts,tsx}'],
  extends: [js.configs.recommended, ts.configs.strictTypeChecked, solid],
  languageOptions: { parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname } },
});
