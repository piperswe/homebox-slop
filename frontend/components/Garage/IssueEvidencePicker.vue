<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { isExternalURLAttachment } from "~/lib/attachments/media";
  import { Button } from "~/components/ui/button";
  import type { EvidenceLink, ItemAttachment } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    groupId: string;
    itemId: string;
    recordKey?: string;
    attachments: ItemAttachment[];
    task?: boolean;
    disabled?: boolean;
  }>();
  const value = defineModel<EvidenceLink[]>({ required: true });
  const api = useUserApi();
  const id = ref("");
  const kind = ref("evidence");
  const eligibleAttachments = computed(() =>
    props.attachments.filter(attachment => attachment.type !== "thumbnail" && !isExternalURLAttachment(attachment))
  );
  watch([() => props.groupId, () => props.itemId, () => props.recordKey], () => {
    id.value = "";
    kind.value = "evidence";
  });
  watch(eligibleAttachments, attachments => {
    if (!attachments.some(attachment => attachment.id === id.value)) id.value = "";
  });
  const exists = computed(() => value.value.some(link => link.attachmentId === id.value && link.kind === kind.value));

  function add() {
    if (
      !eligibleAttachments.value.some(attachment => attachment.id === id.value) ||
      exists.value ||
      value.value.length >= 25
    )
      return;
    value.value = [...value.value, { attachmentId: id.value, kind: kind.value }];
    id.value = "";
  }

  function remove(index: number) {
    value.value = value.value.filter((_, i) => i !== index);
  }
</script>

<template>
  <fieldset class="space-y-2" :disabled="disabled">
    <legend class="text-sm font-medium">{{ $t("garage.issues.evidence") }}</legend>
    <ul v-if="value.length" class="space-y-2">
      <li
        v-for="(link, index) in value"
        :key="`${link.attachmentId}-${link.kind}`"
        class="flex flex-wrap items-center gap-2"
      >
        <a
          :href="api.garage.serviceEvidenceURL(props.groupId, link.itemId ?? props.itemId, link.attachmentId)"
          target="_blank"
          rel="noopener noreferrer"
          class="break-all underline"
        >
          {{ attachments.find(a => a.id === link.attachmentId)?.title ?? $t("service_log.linked_file") }}
          · {{ $t(`garage.issues.evidence_kind.${link.kind}`) }}
        </a>
        <Button type="button" variant="outline" size="sm" @click="remove(index)">{{ $t("global.remove") }}</Button>
      </li>
    </ul>
    <div v-if="eligibleAttachments.length" class="flex flex-wrap items-end gap-2">
      <label class="grid flex-1 gap-1 text-sm">
        {{ $t("service_log.attachment") }}
        <FormSelect
          v-model="id"
          :options="[
            { value: '', label: $t('garage.issues.select_attachment') },
            ...eligibleAttachments.map(attachment => ({ value: attachment.id, label: attachment.title })),
          ]"
        />
      </label>
      <label v-if="task" class="grid gap-1 text-sm">
        {{ $t("garage.issues.evidence_kind_label") }}
        <FormSelect
          v-model="kind"
          :options="
            ['evidence', 'before', 'after'].map(choice => ({
              value: choice,
              label: $t(`garage.issues.evidence_kind.${choice}`),
            }))
          "
        />
      </label>
      <Button type="button" variant="outline" :disabled="!id || exists || value.length >= 25" @click="add">{{
        $t("garage.issues.link_file")
      }}</Button>
    </div>
  </fieldset>
</template>
