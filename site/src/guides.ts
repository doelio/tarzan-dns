// The two "what to do" pages: which timeline rows each one explains, the
// addresses a reader should look for in their settings, and the address under
// each language root. The slug is the same in every language so the language
// switcher lands on the same page.
export type Guide = {
  id: "be" | "fr"; // key under "guide." in the string tables
  slug: string;
  events: string[]; // ids from `events` in resolvers.ts; dates, facts and sources come from there
  dead: { name: string; addresses: string[] }[];
};

export const guides: Guide[] = [
  {
    id: "be",
    slug: "1111-belgium/",
    events: ["cloudflare"],
    dead: [{ name: "Cloudflare", addresses: ["1.1.1.1", "1.0.0.1", "2606:4700:4700::1111", "2606:4700:4700::1001"] }],
  },
  {
    id: "fr",
    slug: "quad9-opendns-france/",
    events: ["quad9", "opendns"],
    dead: [
      { name: "Quad9", addresses: ["9.9.9.9", "149.112.112.112", "2620:fe::fe", "2620:fe::9"] },
      { name: "OpenDNS", addresses: ["208.67.222.222", "208.67.220.220", "2620:119:35::35", "2620:119:53::53"] },
    ],
  },
];

// The resolvers the pages suggest for typing in by hand, by catalog id, in
// the order shown. Each must have an unfiltered variant, must not apply
// blocking orders, and must answer plain DNS on port 53 at its bootstrap
// addresses (checked with dig, December 2026). The first two supply the
// worked example.
export const picks = ["dnssb", "ffmuc", "adguard"];
