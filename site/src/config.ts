// The version on the download buttons, and where they point. Files under
// /download are copied in by `npm run downloads` from the app's build output.
export const version = "0.3.0";
export const downloads = {
  mac: "/download/tarzanDNS-mac.zip",
  windows: "/download/tarzanDNS-windows.exe",
  linux: "/download/tarzanDNS-linux-amd64.deb",
  linuxBinary: "/download/tarzanDNS-linux-amd64",
};
export const repo = "https://github.com/doelio/tarzan-dns";

// The DNS check: the zone the browser is made to look a random name up in,
// and where the page then asks which resolver came for it (cmd/whoasks).
export const check = { zone: "ask.tarzandns.eu", api: "https://whoasks.tarzandns.eu" };
