<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { useTagStore } from "~/stores/tags";
  import type { ConfigCaptureModel } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    item: { name: string; description?: string; manufacturer?: string; modelNumber?: string };
    itemId?: string;
    photos?: { primary?: boolean; file: File }[];
    attachments?: unknown[];
  }>();
  const selected = defineModel<string[]>({ required: true });
  const store = useTagStore();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const { t } = useI18n();
  const model = ref<ConfigCaptureModel>();
  const pending = ref(false);
  const message = ref("");
  const suggestions = ref<string[]>([]);
  const available = computed(() => store.tags.filter(tag => !selected.value.includes(tag.id)));
  const identity = computed(() => ({
    itemId: props.itemId,
    name: props.item.name,
    description: props.item.description,
    manufacturer: props.item.manufacturer,
    modelNumber: props.item.modelNumber,
  }));
  let active: AbortController | undefined;
  function reset() {
    active?.abort();
    active = undefined;
    pending.value = false;
    message.value = "";
    suggestions.value = [];
  }
  watch(
    [tenant, session, readOnly],
    async ([group, user, offline], _, cleanup) => {
      reset();
      model.value = undefined;
      if (!group || !user || offline) return;
      const request = new AbortController();
      cleanup(() => request.abort());
      const response = await api.tags.suggestionModel(request.signal).catch(() => null);
      if (!request.signal.aborted && response && !response.error && !response.fromCache && response.data?.model) {
        model.value = response.data;
      }
    },
    { immediate: true }
  );
  watch([identity, () => props.photos, () => props.attachments, () => store.tags], reset, {
    deep: true,
    flush: "sync",
  });
  watch(
    selected,
    () => {
      if (pending.value) reset();
      else suggestions.value = suggestions.value.filter(id => !selected.value.includes(id));
    },
    { deep: true }
  );
  onBeforeUnmount(reset);

  async function draftPhoto(file: File) {
    const image = await createImageBitmap(file);
    try {
      const scale = Math.min(1, 1024 / Math.max(image.width, image.height));
      const canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(image.width * scale));
      canvas.height = Math.max(1, Math.round(image.height * scale));
      const ctx = canvas.getContext("2d")!;
      ctx.fillStyle = "white";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
      return await new Promise<Blob>((resolve, reject) =>
        canvas.toBlob(
          blob => (blob && blob.size <= 2 * 1024 * 1024 ? resolve(blob) : reject(new Error("photo"))),
          "image/jpeg",
          0.85
        )
      );
    } finally {
      image.close();
    }
  }

  async function suggest() {
    const group = tenant.value;
    if (!model.value || !group || pending.value) return;
    reset();
    const request = new AbortController();
    active = request;
    pending.value = true;
    const data = new FormData();
    data.append("draft", JSON.stringify({ ...identity.value, selected: selected.value }));
    let preparing = true;
    try {
      if (model.value.vision && props.photos) {
        const photos = [...props.photos].sort((a, b) => Number(!!b.primary) - Number(!!a.primary)).slice(0, 3);
        for (const photo of photos) {
          data.append("photos", await draftPhoto(photo.file), "photo.jpg");
          if (request.signal.aborted) return;
        }
      }
      preparing = false;
      const result = await api.tags.suggest(data, group, request.signal);
      if (request.signal.aborted) return;
      if (result.error) {
        const errors: Record<number, string> = { 400: "photo", 413: "large", 422: "limit", 429: "busy_error" };
        message.value = errors[result.status] ?? "failed";
        return;
      }
      suggestions.value = result.data.filter(id => available.value.some(tag => tag.id === id));
      if (!suggestions.value.length) message.value = "empty";
    } catch {
      if (!request.signal.aborted) message.value = preparing ? "photo" : "failed";
    } finally {
      if (active === request) pending.value = false;
    }
  }
  function label(id: string) {
    const tag = store.tags.find(tag => tag.id === id);
    return [
      ...store
        .getAncestors([id])
        .reverse()
        .map(t => t.name),
      tag?.name,
    ].join(" / ");
  }
</script>
<template>
  <div v-if="model && available.length" class="flex min-w-0 flex-col gap-2 px-1">
    <div class="flex flex-wrap items-center gap-2">
      <Button type="button" variant="outline" size="sm" :disabled="pending || !item.name.trim()" @click="suggest">
        {{ t(pending ? "components.tag.suggestions.busy" : "components.tag.suggestions.action") }}
      </Button>
      <span class="break-all text-xs text-muted-foreground">{{ model.model }}</span>
    </div>
    <p class="text-xs text-muted-foreground">
      {{
        t(model.vision ? "components.tag.suggestions.vision" : "components.tag.suggestions.text", {
          provider: model.provider === "cloudflare" ? "Workers AI" : "OpenRouter",
        })
      }}
    </p>
    <div v-if="suggestions.length" class="flex flex-wrap gap-2">
      <Button
        v-for="id in suggestions"
        :key="id"
        type="button"
        variant="secondary"
        size="sm"
        class="h-auto min-h-8 max-w-full whitespace-normal break-words py-1"
        :aria-label="t('components.tag.suggestions.add', { tag: label(id) })"
        @click="selected = [...selected, id]"
        >+ {{ label(id) }}</Button
      >
    </div>
    <p v-if="message" role="status" class="text-sm">{{ t("components.tag.suggestions." + message) }}</p>
  </div>
</template>
