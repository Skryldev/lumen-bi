import { defineConfig } from 'orval'

// Generates the typed API client + TanStack Query hooks from ../api/openapi.yaml.
// Run via `make gen`. Output is committed; CI fails on drift.
export default defineConfig({
  lumen: {
    input: '../api/openapi.yaml',
    output: {
      target: './src/api/generated/client.ts',
      schemas: './src/api/generated/model',
      client: 'react-query',
      httpClient: 'fetch',
      mode: 'tags-split',
      baseUrl: '/api',
      prettier: false,
      override: {
        mutator: {
          path: './src/api/client.ts',
          name: 'apiFetch',
        },
        query: {
          useQuery: true,
        },
      },
    },
  },
})
