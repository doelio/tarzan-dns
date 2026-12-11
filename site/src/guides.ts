// The "what to do" pages, one per switch-off. Each names the timeline rows it
// is about (dates and sources come from `events` in resolvers.ts), the
// addresses a reader should look for in their settings, the operator's own
// announcement, and how much of a story the string tables hold for it. The
// slug is the same in every language so the language switcher lands on the
// same page.
import type { ImageMetadata } from "astro";
import cloudflareBelgium from "./assets/sources/cloudflare-belgium.webp";
import ciscoBelgium from "./assets/sources/cisco-belgium.webp";
import quad9France from "./assets/sources/quad9-france.webp";

export type Guide = {
  id: "be" | "ob" | "fr"; // key under "guide." in the string tables
  slug: string;
  cc: "BE" | "FR";
  date: string; // the day lookups stop, for the countdown
  events: string[]; // ids from `events` in resolvers.ts
  dead: { name: string; addresses: string[] }[];
  // The announcement the page quotes and shows: a screenshot, and where to read it.
  shot: { image: ImageMetadata; href: string };
  timeline: string[]; // keys under "tl."; a row may be shared between pages
  facts: number; // guide.<id>.fact.1 … n
  why: boolean; // has guide.<id>.why.q and .a
};

const cloudflare = { name: "Cloudflare", addresses: ["1.1.1.1", "1.0.0.1", "2606:4700:4700::1111", "2606:4700:4700::1001"] };
const opendns = { name: "OpenDNS", addresses: ["208.67.222.222", "208.67.220.220", "2620:119:35::35", "2620:119:53::53"] };
const quad9 = { name: "Quad9", addresses: ["9.9.9.9", "149.112.112.112", "2620:fe::fe", "2620:fe::9"] };

export const guides: Guide[] = [
  {
    id: "ob",
    slug: "opendns-belgium/",
    cc: "BE",
    date: "2026-12-17",
    events: ["opendnsbe"],
    dead: [opendns],
    shot: { image: ciscoBelgium, href: "https://community.cisco.com/t5/security-knowledge-base/opendns-service-unavailable-to-users-in-belgium/ta-p/5590519" },
    timeline: ["brussels", "cisco", "opendnsbe", "cloudflare"],
    facts: 4,
    why: false,
  },
  {
    id: "be",
    slug: "1111-belgium/",
    cc: "BE",
    date: "2027-01-02",
    events: ["cloudflare"],
    dead: [cloudflare],
    shot: { image: cloudflareBelgium, href: "https://blog.cloudflare.com/1111-withdrawal-from-belgium/" },
    timeline: ["brussels", "fight", "announce", "opendnsbe", "cloudflare"],
    facts: 6,
    why: true,
  },
  {
    id: "fr",
    slug: "quad9-opendns-france/",
    cc: "FR",
    date: "2026-11-24",
    events: ["quad9", "opendns"],
    dead: [quad9, opendns],
    shot: { image: quad9France, href: "https://quad9.net/news/blog/au-revoir-france/" },
    timeline: ["canal", "bein", "ruling", "expiry", "quad9"],
    facts: 6,
    why: true,
  },
];

// The resolvers the pages suggest for typing in by hand, by catalog id, in
// the order shown. Each must have an unfiltered variant, must not apply
// blocking orders, and must answer plain DNS on port 53 at its bootstrap
// addresses (checked with dig, December 2026). The first two supply the
// worked example.
export const picks = ["dnssb", "ffmuc", "adguard"];

// What the DNS check says about each operator it can recognise: the guide to
// send the visitor to, and the time zones in which the switch-off is theirs.
export const verdicts: Record<string, { guide: Guide["id"] | null; zones: string[] }> = {
  cloudflare: { guide: "be", zones: ["Europe/Brussels"] },
  opendns: { guide: "ob", zones: ["Europe/Brussels", "Europe/Paris"] },
  quad9: { guide: "fr", zones: ["Europe/Paris"] },
  google: { guide: null, zones: [] },
};
