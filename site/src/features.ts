// The pages about one setting each. The slug is the same in every language,
// so the language switcher lands on the same page.
export type Feature = {
  id: "ex" | "nw"; // key in the string tables
  slug: string;
  examples?: string[]; // what one might type
  command?: string; // the same thing in tarzand
};

export const features: Feature[] = [
  { id: "ex", slug: "exceptions/", examples: ["lan", "fritz.box", "corp.example"], command: "tarzand up -direct lan,corp.example" },
  { id: "nw", slug: "networks/" },
];
