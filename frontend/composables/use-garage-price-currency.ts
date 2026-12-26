export function useGaragePriceCurrency(
  collection: string,
  exponent: number,
  existing: { currency?: string | null; currencyExponent: number; totalMinor?: number | null } | undefined,
  isCurrent: () => boolean
) {
  const api = useUserApi();
  const base = collection.toLowerCase();
  const currency = ref(existing?.currency?.toLowerCase() || base);
  const available = ref<{ code: string; decimals: number }[]>([]);
  const foreign = computed(() => currency.value !== base);
  const priceExponent = computed(() => {
    if (existing?.totalMinor != null && existing.currency?.toLowerCase() === currency.value)
      return existing.currencyExponent;
    if (!foreign.value) return exponent;
    return available.value.find(choice => choice.code.toLowerCase() === currency.value)?.decimals ?? -1;
  });

  onMounted(async () => {
    const result = await api.group.currencies();
    if (!result.error && isCurrent()) available.value = result.data;
  });

  const choices = computed(() =>
    [
      ...new Set([base, existing?.currency?.toLowerCase(), ...available.value.map(value => value.code.toLowerCase())]),
    ].filter((value): value is string => !!value)
  );
  return { currency, foreign, choices, priceExponent };
}
