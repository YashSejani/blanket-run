import type { NextConfig } from "next";

// Static export: the site is plain HTML/JS on Amplify Hosting and talks to the
// API Gateway URL baked in at build time (NEXT_PUBLIC_API_URL).
// Cache Components and Partial Prefetching are not supported with static exports.
const nextConfig: NextConfig = {
  output: "export",
  images: { unoptimized: true },
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default nextConfig;
