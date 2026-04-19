// eslint.config.mjs — ESLint v9 flat-config for Next.js 16
// eslint-config-next v16 exports a flat-config array directly
import nextConfig from "eslint-config-next";

/** @type {import("eslint").Linter.FlatConfig[]} */
const config = [
  ...nextConfig,
  {
    // Project-wide overrides — keep these minimal; real rules live in nextConfig
    rules: {
      // Allow unused vars prefixed with _ (common for destructuring)
      "@typescript-eslint/no-unused-vars": ["warn", { argsIgnorePattern: "^_", varsIgnorePattern: "^_" }],
      // Allow explicit any in rare cases — warn rather than error
      "@typescript-eslint/no-explicit-any": "warn",
    },
  },
];

export default config;
