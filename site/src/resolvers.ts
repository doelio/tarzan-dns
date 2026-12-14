// What the site says about each resolver beyond the app's catalog: who runs
// it, where it answers from, and its stance on logs and blocking orders.
// Each entry was read off the operator's own pages (December 2026).
export type Meta = {
  operator: string;
  type: "company" | "nonprofit" | "individual" | "state";
  servers: string; // key under "servers." in the string tables
  logs: string; // key under "logs."
  orders: string; // key under "orders."
  ordered?: boolean; // true when it applies blocking orders
  source: string;
};

export const meta: Record<string, Meta> = {
  dnssb: { operator: "xTom GmbH", type: "company", servers: "anycast30", logs: "none", orders: "none", source: "https://dns.sb/" },
  dnsforge: { operator: "adminForge", type: "individual", servers: "de", logs: "none", orders: "none", source: "https://dnsforge.de/" },
  ledns: { operator: "Maiko Bossuyt", type: "individual", servers: "ledns", logs: "limited", orders: "none", source: "https://ledns.eu/" },
  adguard: { operator: "Adguard Software Ltd", type: "company", servers: "anycast", logs: "unstated", orders: "none", source: "https://adguard-dns.io/en/public-dns.html" },
  dnsbunker: { operator: "Patrick Scholing", type: "individual", servers: "frankfurt", logs: "none", orders: "zero", source: "https://dnsbunker.org/" },
  appliedprivacy: { operator: "Foundation for Applied Privacy", type: "nonprofit", servers: "vienna", logs: "unstated", orders: "none", source: "https://applied-privacy.net/services/dns/" },
  ffmuc: { operator: "Freie Netze München e.V.", type: "nonprofit", servers: "ffmuc", logs: "short", orders: "none", source: "https://dns-setup.ffmuc.net/" },
  digitalcourage: { operator: "Digitalcourage e.V.", type: "nonprofit", servers: "de1", logs: "errors", orders: "none", source: "https://digitalcourage.de/support/zensurfreier-dns-server" },
  dns4eu: { operator: "Whalebone", type: "company", servers: "eu", logs: "anon", orders: "eu", ordered: true, source: "https://www.joindns4.eu/about" },
  nksc: { operator: "NKSC, KTU DOMREG", type: "state", servers: "lt", logs: "unstated", orders: "lt", ordered: true, source: "https://en.ktu.edu/news/lithuanian-national-cyber-security-centre-launched-a-new-fraud-protection-tool/" },
  certlv: { operator: "CERT.LV, NIC.LV", type: "state", servers: "lv", logs: "cert", orders: "lv", ordered: true, source: "https://dnsmuris.lv/" },
  uncensoreddns: { operator: "Thomas Steen Rasmussen", type: "individual", servers: "dk", logs: "none", orders: "none", source: "https://blog.uncensoreddns.org/dns-servers/" },
  cznic: { operator: "CZ.NIC", type: "nonprofit", servers: "cz", logs: "anon", orders: "none", source: "https://www.nic.cz/odvr/" },
  restena: { operator: "Fondation Restena", type: "nonprofit", servers: "lu", logs: "minimum", orders: "none", source: "https://www.restena.lu/en/service/public-dns-resolver" },
  dns4all: { operator: "SIDN", type: "nonprofit", servers: "anycast", logs: "none", orders: "sanctions", ordered: true, source: "https://dns4all.eu/" },
  fdn: { operator: "French Data Network", type: "nonprofit", servers: "fr", logs: "none", orders: "none", source: "https://www.fdn.fr/actions/dns/" },
  aquilenet: { operator: "Aquilenet", type: "nonprofit", servers: "fr", logs: "none", orders: "none", source: "https://dns.aquilenet.fr/" },
  lacontrevoie: { operator: "La Contre-Voie", type: "nonprofit", servers: "de", logs: "conn14", orders: "none", source: "https://lacontrevoie.fr/en/services/doh/" },
  dismail: { operator: "Stefan Sieg", type: "individual", servers: "de", logs: "errors3", orders: "none", source: "https://dismail.de/info.html" },
};

export const events = [
  { id: "opendns", source: "https://torrentfreak.com/opendns-suspends-service-in-france-due-to-canal-piracy-blocking-order-240629/" },
  { id: "italy", source: "https://torrentfreak.com/italy-fines-cloudflare-e14-million-for-refusing-to-filter-pirate-sites-on-public-1-1-1-1-dns/" },
  { id: "quad9", source: "https://torrentfreak.com/quad9-exits-france-as-expired-piracy-order-lingers-at-google-and-isps/" },
  { id: "opendnsbe", source: "https://community.cisco.com/t5/security-knowledge-base/opendns-service-unavailable-to-users-in-belgium/ta-p/5590519" },
  { id: "cloudflare", source: "https://blog.cloudflare.com/1111-withdrawal-from-belgium/" },
];
