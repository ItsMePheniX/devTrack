// Playwright runs the config and the tests in Node. The project doesn't
// install @types/node, so declare the one Node global they read.
// App code runs in the browser and must use import.meta.env instead.
declare const process: { env: Record<string, string | undefined> }
