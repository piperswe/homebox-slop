<script setup lang="ts">
  import { sha256 } from "@noble/hashes/sha2.js";
  import { bytesToHex } from "@noble/hashes/utils.js";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { useTagStore } from "~/stores/tags";
  import { joinPath } from "~/lib/path";
  import type { TagModel } from "~/lib/api/types/data-contracts";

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
  const model = ref<TagModel>();
  const pending = ref(false);
  const message = ref("");
  const reviewing = ref(false);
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
      const response = await api.tags.suggestionModel(request.signal, group).catch(() => null);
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
      else suggestions.value = suggestions.value.filter(id => reviewing.value === selected.value.includes(id));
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

  async function suggest(review = false) {
    const group = tenant.value;
    if (!model.value || !group || pending.value) return;
    reset();
    const request = new AbortController();
    active = request;
    reviewing.value = review;
    pending.value = true;
    const data = new FormData();
    data.append("draft", JSON.stringify({ ...identity.value, selected: selected.value, flow: model.value.flow }));
    let preparing = true;
    try {
      if (model.value.vision && props.photos) {
        const photos = [...props.photos].sort((a, b) => Number(!!b.primary) - Number(!!a.primary)).slice(0, 3);
        for (const photo of photos) {
          try {
            const digest = bytesToHex(sha256(new Uint8Array(await photo.file.arrayBuffer())));
            if (request.signal.aborted) return;
            const check = await api.receipts.contains(group, digest, request.signal);
            if (request.signal.aborted) return;
            if (check.error || check.fromCache || check.data?.contains !== false) {
              message.value = "receipt";
              return;
            }
          } catch {
            if (!request.signal.aborted) message.value = "receipt";
            return;
          }
          data.append("photos", await draftPhoto(photo.file), "photo.jpg");
          if (request.signal.aborted) return;
        }
      }
      preparing = false;
      const result = await api.tags.suggest(data, group, request.signal, review);
      if (request.signal.aborted) return;
      if (result.status === 409 || model.value.flow) {
        const fresh = await api.tags.suggestionModel(request.signal, group);
        if (request.signal.aborted) return;
        if (fresh.error || fresh.fromCache || !fresh.data?.model || fresh.data.flow !== model.value?.flow) {
          model.value = !fresh.error && !fresh.fromCache && fresh.data?.model ? fresh.data : undefined;
          message.value = "changed";
          return;
        }
      }
      if (result.error) {
        const errors: Record<number, string> = { 400: "photo", 413: "large", 422: "limit", 429: "busy_error" };
        message.value = errors[result.status] ?? "failed";
        return;
      }
      suggestions.value = result.data.filter(id =>
        review
          ? selected.value.includes(id) && store.tags.some(tag => tag.id === id)
          : available.value.some(tag => tag.id === id)
      );
      if (!suggestions.value.length) message.value = review ? "review_empty" : "empty";
    } catch {
      if (!request.signal.aborted) message.value = preparing ? "photo" : "failed";
    } finally {
      if (active === request) pending.value = false;
    }
  }
  function label(id: string) {
    const tag = store.tags.find(tag => tag.id === id);
    const above = store.getAncestors([id]).reverse();
    return joinPath([...above, ...(tag ? [tag] : [])].map(t => t.name));
  }
</script>
<template>
  <div v-if="model && (available.length || (model.review && selected.length))" class="flex min-w-0 flex-col gap-2 px-1">
    <div class="flex flex-wrap items-center gap-2">
      <Button
        v-if="available.length"
        type="button"
        variant="outline"
        size="sm"
        :disabled="pending || !item.name.trim()"
        @click="suggest()"
      >
        {{ t(pending ? "components.tag.suggestions.busy" : "components.tag.suggestions.action") }}
      </Button>
      <Button
        v-if="model.review && selected.length"
        type="button"
        variant="outline"
        size="sm"
        :disabled="pending || !item.name.trim()"
        @click="suggest(true)"
        >{{ t("components.tag.suggestions.review") }}</Button
      >
      <span class="break-all text-xs text-muted-foreground">{{ model.model }}</span>
    </div>
    <p class="text-xs text-muted-foreground">
      {{
        t(model.vision ? "components.tag.suggestions.vision" : "components.tag.suggestions.text", {
          provider: model.recipient || (model.provider === "cloudflare" ? "Workers AI" : "OpenRouter"),
        })
      }}
    </p>
    <p v-if="model.flow" class="text-xs text-muted-foreground">
      {{ t("components.tag.suggestions.cost", { fields: model.fields.map(f => t("ai.fields." + f)).join(", ") }) }}
    </p>
    <p v-if="reviewing && suggestions.length" role="status" class="text-sm">
      {{ t("components.tag.suggestions.review_hint") }}
    </p>
    <div v-if="suggestions.length" class="flex flex-wrap gap-2">
      <Button
        v-for="id in suggestions"
        :key="id"
        type="button"
        variant="outline"
        size="sm"
        class="h-auto min-h-8 max-w-full whitespace-normal break-words py-1"
        :aria-label="
          t(reviewing ? 'components.tag.suggestions.remove' : 'components.tag.suggestions.add', { tag: label(id) })
        "
        @click="selected = reviewing ? selected.filter(value => value !== id) : [...selected, id]"
        >{{ reviewing ? "−" : "+" }} {{ label(id) }}</Button
      >
    </div>
    <p v-if="message" role="status" class="text-sm">{{ t("components.tag.suggestions." + message) }}</p>
  </div>
</template>
