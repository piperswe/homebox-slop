import type { ComputedRef, Ref } from "vue";
import { scorePassword } from "~~/lib/passwords";

export interface PasswordScore {
  score: ComputedRef<number>;
  level: ComputedRef<"very_weak" | "weak" | "good" | "strong" | "very_strong">;
  isValid: ComputedRef<boolean>;
}

export function usePasswordScore(pw: Ref<string>, min = 30): PasswordScore {
  const score = computed(() => {
    return scorePassword(pw.value) || 0;
  });

  /** The name of the level in `components.global.password_score.levels`. */
  const level = computed(() => {
    if (score.value < 20) return "very_weak";
    if (score.value < 40) return "weak";
    if (score.value < 60) return "good";
    if (score.value < 80) return "strong";
    return "very_strong";
  });

  const isValid = computed(() => {
    return score.value >= min;
  });

  return {
    score,
    isValid,
    level,
  };
}
