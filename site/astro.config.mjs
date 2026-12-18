import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";

const repo = "https://github.com/NoamCohen48/polybridge";

export default defineConfig({
  site: "https://noamcohen48.github.io",
  base: "/polybridge",
  integrations: [
    starlight({
      title: "PolyBridge",
      description: "Write Terraform and OpenTofu providers in any language.",
      favicon: "/favicon.svg",
      social: [{ icon: "github", label: "GitHub", href: repo }],
      editLink: { baseUrl: `${repo}/edit/main/site/` },
      customCss: [
        "@fontsource-variable/bricolage-grotesque",
        "@fontsource/ibm-plex-sans/400.css",
        "@fontsource/ibm-plex-sans/500.css",
        "@fontsource/ibm-plex-sans/600.css",
        "@fontsource/ibm-plex-mono/400.css",
        "@fontsource/ibm-plex-mono/500.css",
        "./src/styles/tokens.css",
        "./src/styles/docs.css",
      ],
      expressiveCode: { themes: ["github-dark-dimmed", "github-light"] },
      sidebar: [
        { label: "Start here", items: [{ slug: "docs/introduction" }, { slug: "docs/install" }] },
        {
          label: "Use a provider",
          items: [{ slug: "docs/using-providers" }, { slug: "docs/cli" }, { slug: "docs/configuration" }],
        },
        {
          label: "Write a provider",
          items: [
            { slug: "docs/writing-providers" },
            {
              label: "Python SDK",
              items: [
                { slug: "docs/sdks/python/quickstart" },
                { slug: "docs/sdks/python/guide" },
                { slug: "docs/sdks/python/reference" },
              ],
            },
          ],
        },
        { label: "Help", items: [{ slug: "docs/troubleshooting" }, { slug: "docs/how-it-works" }] },
      ],
    }),
  ],
});
