// Round flags drawn on a 24-unit square, shared in spirit with the app.
export const flags: Record<string, string> = {
  DE: '<rect width="24" height="8" fill="#111"/><rect y="8" width="24" height="8" fill="#d00"/><rect y="16" width="24" height="8" fill="#ffce00"/>',
  FR: '<rect width="8" height="24" fill="#0055a4"/><rect x="8" width="8" height="24" fill="#fff"/><rect x="16" width="8" height="24" fill="#ef4135"/>',
  AT: '<rect width="24" height="24" fill="#ed2939"/><rect y="8" width="24" height="8" fill="#fff"/>',
  LT: '<rect width="24" height="8" fill="#fdb913"/><rect y="8" width="24" height="8" fill="#006a44"/><rect y="16" width="24" height="8" fill="#c1272d"/>',
  LV: '<rect width="24" height="24" fill="#9e3039"/><rect y="9.6" width="24" height="4.8" fill="#fff"/>',
  CZ: '<rect width="24" height="12" fill="#fff"/><rect y="12" width="24" height="12" fill="#d7141a"/><path d="M0 0 12 12 0 24Z" fill="#11457e"/>',
  CY: '<rect width="24" height="24" fill="#fff"/><path d="M5 12.3c1-2 4-2.4 6.500-2.200 2-.2 4.500-1.400 8-2.600-1.200 1.800-2.900 3-3.900 4-.6 1.200-2.200 2-3.800 1.800-1.200 1-2.800.8-3.400 0-1.400.4-2.800 0-3.400-1Z" fill="#d57800"/><path d="M8 16.500c1.500 1.300 3 1.600 4 1.600s2.500-.3 4-1.600" fill="none" stroke="#4e5b31" stroke-width="1.200" stroke-linecap="round"/>',
  BE: '<rect width="8" height="24" fill="#111"/><rect x="8" width="8" height="24" fill="#fdda24"/><rect x="16" width="8" height="24" fill="#ef3340"/>',
  IT: '<rect width="8" height="24" fill="#009246"/><rect x="8" width="8" height="24" fill="#fff"/><rect x="16" width="8" height="24" fill="#ce2b37"/>',
  ES: '<rect width="24" height="24" fill="#aa151b"/><rect y="7" width="24" height="10" fill="#f1bf00"/>',
  DK: '<rect width="24" height="24" fill="#c8102e"/><rect x="7" width="3.4" height="24" fill="#fff"/><rect y="10.3" width="24" height="3.4" fill="#fff"/>',
  LU: '<rect width="24" height="8" fill="#ef3340"/><rect y="8" width="24" height="8" fill="#fff"/><rect y="16" width="24" height="8" fill="#00a3e0"/>',
  NL: '<rect width="24" height="8" fill="#ae1c28"/><rect y="8" width="24" height="8" fill="#fff"/><rect y="16" width="24" height="8" fill="#21468b"/>',
  PT: '<rect width="24" height="24" fill="#da291c"/><rect width="9.6" height="24" fill="#046a38"/><circle cx="9.6" cy="12" r="3.4" fill="#ffe900"/>',
};

// Twelve five-pointed stars in a ring, for the EU mark (24-unit square).
const star = "M0-1 .225-.309H.951L.363.118.588.809 0 .382-.588.809-.363.118-.951-.309H-.225Z";
export const euStars = Array.from({ length: 12 }, (_, i) => {
  const a = (i * Math.PI) / 6;
  return `<path transform="translate(${(12 + 7.2 * Math.sin(a)).toFixed(2)} ${(12 - 7.2 * Math.cos(a)).toFixed(2)}) scale(1.25)" d="${star}"/>`;
}).join("");
