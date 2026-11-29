export default {
  extends: ['@commitlint/config-conventional'],

  rules: {
    // Allowed commit types
    'type-enum': [
      2,
      'always',
      [
        'feat',
        'fix',
        'docs',
        'style',
        'refactor',
        'test',
        'chore',
        'revert',
        'perf',
        'build',
        'ci',
      ],
    ],

    // Header constraints
    'header-min-length': [2, 'always', 10],
    'header-max-length': [2, 'always', 160],

    // Body constraints
    'body-max-line-length': [2, 'always', 120],
  },
};
