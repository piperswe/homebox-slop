<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiPrinter from "~icons/mdi/printer";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiLoading from "~icons/mdi/loading";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
  } from "@/components/ui/dropdown-menu";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { usbSupported } from "~/lib/ptouch/usb";
  import { downloadBlob } from "~/lib/share";

  const props = withDefaults(
    defineProps<{
      /** What the label is for */
      type: "item" | "location";
      id: string;
      /** Shown in the print queue */
      name: string;
      variant?: "default" | "outline";
    }>(),
    { variant: "default" }
  );

  const { t } = useI18n();
  const { openDialog } = useDialog();
  const {
    isQuickPrintAvailable,
    quickPrintHint,
    quickPrintItems,
    quickPrintLocations,
    defaultTemplateId,
    labelPrinting,
  } = useQuickPrint();
  const { templates } = useLabelTemplates();
  const { render, renderLocations } = useLabelTemplateActions();

  const busy = ref(false);

  const queueLabels = useQueueLabels();
  const { find: findPreset } = useLabelPresetLookup();

  const defaultTemplate = computed(() => templates.value?.find(tpl => tpl.id === defaultTemplateId.value) ?? null);

  const canQueue = computed(() => !!findPreset(defaultTemplate.value?.preset)?.tapeMm && usbSupported());

  function addToQueue() {
    const template = defaultTemplate.value;
    if (busy.value || !template || !canQueue.value) return;
    queueLabels([{ templateId: template.id, kind: props.type, entityId: props.id, name: props.name, copies: 1 }]);
  }

  function openChooser() {
    openDialog(DialogID.PrintLabelTemplate, {
      params: props.type === "item" ? { itemIds: [props.id] } : { locationIds: [props.id] },
    });
  }

  function chooseTemplate() {
    if (!busy.value) openChooser();
  }

  async function quickPrint() {
    if (busy.value) return;
    if (!isQuickPrintAvailable.value) {
      openChooser();
      return;
    }
    busy.value = true;
    try {
      const ok = props.type === "item" ? await quickPrintItems([props.id]) : await quickPrintLocations([props.id]);
      if (ok) {
        toast.success(t("components.label_template.print_button.sent"));
      } else {
        openChooser();
      }
    } catch (e) {
      toast.error(t("components.label_template.toast.print_failed"), { description: (e as Error).message });
    } finally {
      busy.value = false;
    }
  }

  async function downloadPng() {
    if (busy.value) return;
    const template = defaultTemplate.value;
    if (!template) {
      openChooser();
      return;
    }
    const { id, type } = props;
    busy.value = true;
    try {
      const blob = type === "item" ? await render(template.id, [id]) : await renderLocations(template.id, [id]);
      downloadBlob(blob, `label-${id}.png`);
      toast.success(t("components.label_template.toast.downloaded"));
    } catch {
      toast.error(t("components.label_template.toast.render_failed"));
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <div class="flex min-w-0 max-w-full items-center">
    <ButtonGroup class="min-w-0 max-w-full">
      <Button
        variant="outline"
        class="w-9 min-w-0 shrink md:w-auto"
        :disabled="busy"
        :aria-label="$t('components.label_template.print_button.print_label')"
        @click="quickPrint"
      >
        <MdiLoading v-if="busy" class="animate-spin" />
        <MdiPrinter v-else />
        <span class="hidden md:inline">{{ $t("components.label_template.print_button.print_label") }}</span>
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <Button
            variant="outline"
            size="icon"
            :disabled="busy"
            class="w-8 shrink-0"
            :aria-label="$t('components.label_template.print_button.more')"
          >
            <MdiChevronDown class="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <!-- To the right of the button, which may be the first of its row, beside the sidebar. -->
        <DropdownMenuContent align="start" class="w-80">
          <template v-if="isQuickPrintAvailable && defaultTemplate">
            <DropdownMenuItem class="flex-col items-start gap-0.5" :disabled="busy" @click="quickPrint">
              <span class="font-medium">
                {{ $t("components.label_template.print_button.quick_with", { template: defaultTemplate.name }) }}
              </span>
              <span class="text-xs text-muted-foreground">
                {{ $t("components.label_template.print_button.quick_hint") }}
              </span>
            </DropdownMenuItem>
          </template>
          <DropdownMenuItem :disabled="busy" @click="chooseTemplate">
            {{ $t("components.label_template.print_button.choose") }}
          </DropdownMenuItem>
          <DropdownMenuItem v-if="canQueue" :disabled="busy" @click="addToQueue">
            {{ $t("components.label_template.queue.add") }}
          </DropdownMenuItem>
          <DropdownMenuItem :disabled="busy" @click="downloadPng">
            {{ $t("components.label_template.print_button.download_png") }}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <!-- Why there is no entry that prints at once, as a note under the ones there are. -->
          <p v-if="quickPrintHint" class="px-2 py-1.5 text-xs text-muted-foreground">
            {{ $t(quickPrintHint, { template: defaultTemplate?.name }) }}
          </p>
          <DropdownMenuItem v-if="labelPrinting" :disabled="busy" as-child>
            <NuxtLink to="/label-templates" class="text-muted-foreground">
              {{
                $t(
                  defaultTemplate
                    ? "components.label_template.print_button.change_default"
                    : "components.label_template.print_button.set_default"
                )
              }}
            </NuxtLink>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </ButtonGroup>
  </div>
</template>
