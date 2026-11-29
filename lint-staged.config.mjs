/** @type {import('lint-staged').Configuration} */
export default {
  '*.{js,ts,tsx,mjs,cjs}': ['prettier --write'],
  'apps/client/**/*.{ts,tsx}': ['eslint --fix'],
  '*.{json,jsonc,md,yml,yaml,css,scss,html}': ['prettier --write'],
  'apps/server-go/**/*.go': ['golangci-lint fmt'],
  'apps/firmware/src/**/*.{c,cpp,h,hpp}': ['clang-format -i'],
  '*.py': ['ruff check --fix', 'ruff format'],
};
