<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { useElementBounding, useElementSize } from "@vueuse/core";
  import { Button } from "~/components/ui/button";
  import type { DraftState } from "~/lib/ai-settings";

  defineProps<{
    state: DraftState;
    busy: boolean;
    error: string;
    notice: string;
    /** Why Review is unavailable, or empty when it can be used. */
    reviewBlocked: string;
    /** Why nothing can be saved, or empty. */
    saveBlocked: string;
    canRollback: boolean;
    rollbackRevision: number;
    /** Why the earlier revision cannot be restored, or empty when it can. */
    rollbackBlocked: string;
    published: number;
    pending: number;
    /** The review of a draft is open, so publishing it is the next step. */
    reviewing: boolean;
  }>();
  const emit = defineEmits<{ save: []; review: []; rollback: [] }>();
  const { t } = useI18n();
  // The page scrolls inside a clipped <main>, where position: sticky has nothing to
  // stick to. So the bar is fixed, and follows the column that this placeholder marks.
  const place = useTemplateRef<HTMLElement>("place");
  const bar = useTemplateRef<HTMLElement>("bar");
  const { left, width } = useElementBounding(place);
  const { height } = useElementSize(bar, undefined, { box: "border-box" });
</script>
<template>
  <div ref="place" :style="{ height: height + 'px' }">
    <div
      ref="bar"
      data-ai-actions
      class="fixed bottom-[calc(var(--bottom-nav-height)+0.5rem)] z-20 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-lg border bg-background px-3 py-2 shadow-lg"
      :style="{ left: left + 'px', width: width + 'px' }"
    >
      <div class="min-w-0 flex-1 basis-56 text-sm">
        <p v-if="error" class="text-destructive" role="alert">{{ error }}</p>
        <p v-else-if="saveBlocked && !busy" class="text-destructive" role="alert">{{ saveBlocked }}</p>
        <p v-else role="status">
          <template v-if="busy">{{ t("ai.working") }}</template>
          <template v-else-if="notice && state !== 'unsaved'">{{ notice }}</template>
          <template v-else>{{ t("ai.state." + state, { revision: published, pending }) }}</template>
        </p>
        <small
          v-if="!error && !busy && !saveBlocked && reviewBlocked && state !== 'unsaved'"
          class="text-muted-foreground"
          >{{ reviewBlocked }}</small
        >
        <small
          v-if="canRollback && rollbackBlocked && !error && !busy"
          class="text-muted-foreground"
          data-ai-no-rollback
          >{{ rollbackBlocked }}</small
        >
      </div>
      <div class="flex flex-wrap gap-2">
        <Button
          size="sm"
          :variant="reviewing ? 'outline' : 'default'"
          :disabled="busy || !!saveBlocked || state !== 'unsaved'"
          @click="emit('save')"
          >{{ t("ai.save") }}</Button
        >
        <Button
          size="sm"
          variant="outline"
          :disabled="busy || !!saveBlocked || !!reviewBlocked"
          :title="reviewBlocked"
          @click="emit('review')"
          >{{ t("ai.plan") }}</Button
        >
        <Button
          v-if="canRollback"
          size="sm"
          variant="outline"
          data-ai-rollback
          :title="rollbackBlocked"
          :disabled="busy || !!rollbackBlocked || state === 'unsaved' || state === 'pending'"
          @click="emit('rollback')"
          >{{ t("ai.rollback", { revision: rollbackRevision }) }}</Button
        >
      </div>
    </div>
  </div>
</template>
