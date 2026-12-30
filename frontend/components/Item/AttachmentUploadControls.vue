<script setup lang="ts">
  import { categoryFor } from "~/lib/attachments/media";
  import { AUTOMATIC_CATEGORY, linkCategory, uploadCategory } from "~/lib/attachments/upload";
  import { useI18n } from "vue-i18n";
  import ItemAttachmentCategoryPicker from "~/components/Item/AttachmentCategoryPicker.vue";
  import type { AttachmentSuggestion } from "~/lib/attachments/organization";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { AttachmentTypes } from "~~/lib/api/types/non-generated";
  import MdiCamera from "~icons/mdi/camera";
  import MdiVideo from "~icons/mdi/video";
  import MdiPaperclip from "~icons/mdi/paperclip";
  import MdiLoading from "~icons/mdi/loading";

  const props = defineProps<{
    /** Draw "attach file" as the edit page's large drop area. */
    dropzone?: boolean;
    /** The edit form to save once the upload finishes. */
    form?: symbol;
  }>();

  const { openDialog } = useDialog();
  const api = useUserApi();
  const { t } = useI18n();
  const uploader = useInjectedAttachmentUploader();
  const { busy, progress } = uploader;

  const category = defineModel<string>({ default: AUTOMATIC_CATEGORY });
  const defaultCategory = category.value;

  const photoInput = ref<HTMLInputElement>();
  const reviewInput = ref<HTMLInputElement>();
  const pending = ref<{ file: File; category: string; suggestions: AttachmentSuggestion[] }[]>([]);
  const categoryNames = shallowRef<Map<string, string>>(new Map());

  let reviewOperation = 0;
  const route = useRoute();
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  watch([() => route.params.id, () => preferences.value.collectionId, () => auth.sessionVersion], () => {
    reviewOperation++;
    pending.value = [];
    category.value = defaultCategory;
    linkURL.value = "";
    linkTitle.value = "";
  });

  function dropFiles(event: DragEvent) {
    const files = Array.from(event.dataTransfer?.files ?? []);
    if (!files.length) return;
    event.preventDefault();
    event.stopPropagation();
    void uploadChosen(files);
  }

  function uploadChosen(files: File[]) {
    const { type, customCategoryId } = uploadCategory(category.value);
    return uploader.upload(files, type, { form: props.form, customCategoryId });
  }

  async function review(event: Event) {
    const files = pickedFiles(event);
    if (!files.length) return;
    const ticket = ++reviewOperation;
    const choice = category.value;
    const requests = Array.from({ length: Math.ceil(files.length / 64) }, (_, index) =>
      api.items.attachments.suggest(
        files.slice(index * 64, (index + 1) * 64).map(file => ({
          filename: file.name,
          mimeType: file.type,
        }))
      )
    );
    const results = await Promise.all(requests);
    if (ticket !== reviewOperation) return;
    pending.value = files.map((file, index) => ({
      file,
      category: choice || categoryFor(file, AttachmentTypes.Photo),
      suggestions: results[Math.floor(index / 64)]?.data?.[index % 64] ?? [],
    }));
  }

  async function uploadReviewed() {
    const files = pending.value;
    const ticket = reviewOperation;
    const id = uploader.itemId.value;
    let uploaded = 0;
    let reused = 0;
    let needsRefresh = false;
    // Remove only files confirmed by the upload response.
    for (const row of files) {
      if (ticket !== reviewOperation) return;
      const { type, customCategoryId } = uploadCategory(row.category);
      const result = await uploader.upload([row.file], type, { customCategoryId, deferFinish: true });
      if (result && result !== "busy") {
        uploaded += result.uploaded;
        reused += result.reused ?? 0;
        needsRefresh ||= result.needsRefresh;
        if (result.failures.length === 0) pending.value = pending.value.filter(item => item !== row);
      }
    }
    if (ticket === reviewOperation) uploader.finishBatch(id, uploaded, reused, props.form, needsRefresh);
  }
  const fileInput = ref<HTMLInputElement>();

  function pickedFiles(event: Event) {
    const input = event.target as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    // Cleared so that picking the same file again still fires change.
    input.value = "";
    return files;
  }

  const linkURL = ref("");
  const linkTitle = ref("");
  async function submitLink() {
    const { type, customCategoryId } = linkCategory(category.value);
    if (await uploader.addLink(linkURL.value, linkTitle.value, type, customCategoryId)) {
      linkURL.value = "";
      linkTitle.value = "";
    }
  }

  function recordVideo() {
    const { type, customCategoryId } = uploadCategory(category.value || AttachmentTypes.Video);
    openDialog(DialogID.ItemVideoUpload, { params: { category: type, form: props.form, customCategoryId } });
  }
</script>

<template>
  <div class="flex w-full flex-col gap-3">
    <button
      v-if="dropzone"
      v-write-guard
      type="button"
      class="grid min-h-24 w-full place-content-center gap-1 border-2 border-dashed border-primary p-2 text-center disabled:opacity-50"
      :disabled="busy"
      @dragover.prevent
      @drop="dropFiles"
      @click="fileInput?.click()"
    >
      <span class="font-medium">{{ $t("components.item.upload_controls.attach_file") }}</span>
      <span class="text-sm">{{ $t("items.drag_and_drop_or_paste") }}</span>
    </button>
    <Button
      v-else
      v-write-guard
      variant="outline"
      type="button"
      class="h-12"
      :disabled="busy"
      @click="fileInput?.click()"
    >
      <MdiPaperclip class="size-5" aria-hidden="true" />
      {{ $t("components.item.upload_controls.attach_file") }}
    </Button>
    <input
      ref="fileInput"
      hidden
      multiple
      type="file"
      data-testid="attach-file-input"
      @change="uploadChosen(pickedFiles($event))"
    />
    <p v-if="category !== AUTOMATIC_CATEGORY" class="text-sm">
      {{
        category === AttachmentTypes.Photo
          ? $t("components.item.upload_controls.saved_as_photo")
          : $t("components.item.upload_controls.saved_as", { category: categoryNames.get(category) ?? category })
      }}
    </p>
    <p v-if="busy" role="status" class="flex items-center justify-center gap-2 text-sm">
      <MdiLoading class="animate-spin" aria-hidden="true" />
      {{ $t("components.item.upload_controls.uploading", { current: progress.current, total: progress.total }) }}
    </p>

    <details class="rounded border">
      <summary class="cursor-pointer p-3 text-sm font-medium">
        {{ $t("components.item.upload_controls.more") }}
      </summary>
      <div class="flex flex-col gap-3 border-t p-3">
        <div class="grid grid-cols-2 gap-2">
          <Button
            v-write-guard
            type="button"
            variant="outline"
            class="h-12"
            :disabled="busy"
            @click="photoInput?.click()"
          >
            <MdiCamera class="size-5" aria-hidden="true" />
            {{ $t("components.item.upload_controls.add_photo") }}
          </Button>
          <Button v-write-guard type="button" variant="outline" class="h-12" :disabled="busy" @click="recordVideo">
            <MdiVideo class="size-5" aria-hidden="true" />
            {{ $t("components.item.upload_controls.record_video") }}
          </Button>
        </div>
        <input
          ref="photoInput"
          hidden
          type="file"
          accept="image/*"
          capture="environment"
          data-testid="add-photo-input"
          @change="uploadChosen(pickedFiles($event))"
        />
        <details class="rounded border p-2">
          <summary>{{ $t("attachment_catalog.add_link") }}</summary>
          <div class="mt-2 grid gap-2">
            <Label class="grid gap-1"
              >{{ $t("attachment_catalog.link_url") }}<Input v-model="linkURL" type="url"
            /></Label>
            <Label class="grid gap-1"
              >{{ $t("attachment_catalog.title") }}<Input v-model="linkTitle" maxlength="255"
            /></Label>
            <Button
              v-write-guard
              variant="outline"
              type="button"
              :disabled="busy || !linkURL || !linkTitle.trim()"
              @click="submitLink"
              >{{ $t("attachment_catalog.add_link") }}</Button
            >
          </div>
        </details>
        <ItemAttachmentCategoryPicker
          v-model="category"
          automatic
          @catalog="
            categoryNames = new Map([
              ...$event.builtins.map(row => [row.id, t(`attachment_catalog.labels.${row.id}`)] as const),
              ...$event.custom.map(row => [row.id, row.name] as const),
            ])
          "
        />
        <Button v-write-guard type="button" variant="outline" :disabled="busy" @click="reviewInput?.click()">
          {{ $t("attachment_catalog.review_files") }}
        </Button>
        <input ref="reviewInput" type="file" hidden multiple @change="review" />
        <fieldset v-if="pending.length" class="grid gap-3 rounded border p-2">
          <legend>{{ $t("attachment_catalog.selected_files") }}</legend>
          <div v-for="(row, index) in pending" :key="index" class="grid gap-2">
            <p class="break-all">{{ row.file.name }}</p>
            <ItemAttachmentCategoryPicker v-model="row.category" />
            <div class="flex flex-wrap gap-1">
              <Button
                v-for="suggestion in row.suggestions"
                :key="suggestion.category"
                type="button"
                size="sm"
                variant="outline"
                :title="suggestion.evidence"
                @click="row.category = suggestion.category"
              >
                {{
                  $t("attachment_catalog.apply_suggestion", {
                    category: categoryNames.get(suggestion.category) ?? suggestion.category,
                  })
                }}
                · {{ $t(`attachment_catalog.suggestion_confidence.${suggestion.confidence}`) }} ·
                {{ $t(`attachment_catalog.suggestion_reason.${suggestion.reason}`) }}: {{ suggestion.evidence }}
              </Button>
            </div>
          </div>
          <Button v-write-guard variant="outline" type="button" :disabled="busy" @click="uploadReviewed">{{
            $t("components.item.upload_controls.add_reviewed")
          }}</Button>
        </fieldset>
      </div>
    </details>
  </div>
</template>
