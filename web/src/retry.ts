/** How often a library looks up titles it didn't find again: days, label. */
export const RETRY_CHOICES: [number, string][] = [
  [1, "Every day"],
  [7, "Every week"],
  [14, "Every two weeks"],
  [30, "Every month"],
  [0, "Never"],
];
