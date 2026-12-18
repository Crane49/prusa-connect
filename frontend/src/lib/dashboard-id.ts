/**
 * The dashboard id an address names: undefined when it names none (the
 * dashboard the home page shows), NaN when what it names is no id.
 */
export const dashboardIdOf = (raw: string | undefined): number | undefined => {
  if (raw === undefined) return undefined;
  const parsed = Number(raw);

  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : Number.NaN;
};
