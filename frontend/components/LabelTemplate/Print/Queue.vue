<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiClose from "~icons/mdi/close";
  import MdiLoading from "~icons/mdi/loading";
  import MdiPrinter from "~icons/mdi/printer";
  import { Button } from "@/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { clampCopies, groupByWidth, limitTo, tapeDots, type QueueEntry, type WidthGroup } from "~/lib/label-queue";
  import { PtouchError } from "~/lib/ptouch/driver";
  import { runQueue } from "~/lib/ptouch/queue";
  import { labelQueueRuns } from "~/composables/use-label-queue";
  import { guardCollectionSwitch } from "~/composables/use-collections";

  const { t } = useI18n();

  const props = defineProps<{ visible?: boolean }>();
  /** Attention: the run waits for an answer here. */
  const emit = defineEmits<{ attention: []; queue: [] }>();

  const queue = useLabelQueue();
  const confirm = useConfirm();
  const ptouch = usePtouch();
  const ptouchMessage = usePtouchMessage();
  const { render, renderLocations } = useLabelTemplateActions();
  const { templates, error: templatesError, refresh: refreshTemplates } = useLabelTemplates();
  const { presets, find: findPreset, error: presetsError, refresh: refreshPresets } = useLabelPresetLookup();

  /** Without both, every entry would look unprintable. */
  const loaded = computed(() => !!templates.value && !!presets.value);
  const templateFor = (id: string) => templates.value?.find(tpl => tpl.id === id);
  const tapeMmFor = (id: string) => findPreset(templateFor(id)?.preset)?.tapeMm;
  const grouped = computed(() => groupByWidth(queue.entries.value, tapeMmFor));

  const printable = computed(() => grouped.value.groups.reduce((sum, group) => sum + group.labels, 0));

  const loadFailed = computed(() => !loaded.value && !!(templatesError.value || presetsError.value));
  const retry = () => Promise.all([refreshTemplates(), refreshPresets()]);

  function setCopies(entry: QueueEntry, event: Event) {
    const input = event.target as HTMLInputElement;
    const copies = clampCopies(Number(input.value));
    // A value that clamps to what is stored changes nothing, so write it back here,
    // with the event that tells Input about it.
    if (input.value !== String(copies)) {
      input.value = String(copies);
      input.dispatchEvent(new Event("input"));
    }
    queue.setCopies(entry.id, copies);
  }

  async function clear() {
    const key = queue.key.value;
    if (running.value) return;
    const { isCanceled } = await confirm.open({
      title: t("confirm.clear_print_queue"),
      message: t("pages.label_templates.queue.clear_confirm"),
      tone: "destructive",
    });
    if (!isCanceled && queue.key.value === key && !running.value) queue.clear();
  }

  // ---------------------------------------------------------------------------
  // Printing
  // ---------------------------------------------------------------------------
  const running = computed(() => !!queue.key.value && labelQueueRuns.has(queue.key.value));
  const progress = ref("");
  /** The entry that stopped the run before anything of its group printed. */
  const failed = ref<{ id: string; message: string }>();
  const promptElement = ref<HTMLElement>();
  const prompt = ref<{ width: number; problem: string; answer: (go: boolean) => void }>();
  let activeRun: AbortController | undefined;
  type Tape = { width: number; dots: number };

  function confirmSwap(width: number, error?: PtouchError) {
    const problem = error ? ptouchMessage(error, width) : "";
    progress.value = "";
    const answered = new Promise<boolean>(resolve => {
      prompt.value = {
        width,
        problem,
        answer: go => {
          prompt.value = undefined;
          resolve(go);
        },
      };
    });
    emit("attention");
    return answered;
  }

  // Also scrolls the prompt into view on a long queue. A tab that is not open cannot take the focus.
  watch(
    [prompt, () => props.visible],
    async ([asked, visible], _before, onCleanup) => {
      let stopped = !asked || !visible;
      onCleanup(() => (stopped = true));
      // A tab shows its content only a moment after it was selected.
      for (let frame = 0; !stopped && frame < 30; frame++) {
        const go = promptElement.value?.querySelector<HTMLElement>("[data-continue]");
        go?.focus();
        if (go && document.activeElement === go) return;
        await new Promise(requestAnimationFrame);
      }
    },
    { flush: "post" }
  );

  /**
   * The images for a group, all made before its job opens: a label that cannot
   * print then costs no tape. Stops early once the run is cancelled.
   */
  async function renderGroup(entries: QueueEntry[], tapeMm: number, tapes: Map<string, Tape>, signal: AbortSignal) {
    const images = new Map<string, Blob>();
    for (const entry of entries) {
      signal.throwIfAborted();
      if (images.has(entry.id)) continue;
      const fail = (key: string) => {
        signal.throwIfAborted();
        failed.value = { id: entry.id, message: t(`pages.label_templates.queue.${key}`, { width: tapeMm }) };
      };
      let image: Blob;
      let height: number;
      try {
        image =
          entry.kind === "location"
            ? await renderLocations(entry.templateId, [entry.entityId])
            : await render(entry.templateId, [entry.entityId]);
        signal.throwIfAborted();
        const bitmap = await createImageBitmap(image);
        height = bitmap.height;
        bitmap.close();
      } catch (error) {
        fail("render_failed");
        throw error;
      }
      signal.throwIfAborted();
      if (tapes.get(entry.templateId)?.dots !== height) {
        fail("wrong_height");
        throw new Error("Wrong label height");
      }
      images.set(entry.id, image);
    }
    return images;
  }

  async function printQueue() {
    const lockName = queue.key.value;
    if (!lockName || running.value || !grouped.value.groups.length) return;
    const controller = new AbortController();
    activeRun = controller;
    labelQueueRuns.set(lockName, controller);
    const { signal } = controller;
    failed.value = undefined;
    const bound = queue.bind();
    // What the button promised. Labels added from now on wait for the next run.
    const asked = bound.read();
    // Loading the page anew would lose track of a job the printer is in the middle of. That holds until it has
    // answered, also when this page is left before.
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    const release = guardCollectionSwitch(() => {
      toast.error(t("pages.label_templates.queue.stop_first"));
      return false;
    });
    try {
      try {
        // First, while the click still counts as a user gesture.
        await ptouch.chooseDevice();
      } catch {
        return;
      }
      if (signal.aborted) return;
      await navigator.locks.request(lockName, { ifAvailable: true }, async lock => {
        if (signal.aborted) return;
        if (!lock) {
          toast.error(t("pages.label_templates.queue.busy_elsewhere"));
          return;
        }
        if (!bound.read().length) return;
        await refreshTemplates();
        if (signal.aborted) return;
        if (templatesError.value || !loaded.value) {
          toast.error(t("pages.label_templates.queue.load_failed"));
          return;
        }
        const tapes = new Map<string, Tape>();
        for (const template of templates.value ?? []) {
          const preset = findPreset(template.preset);
          if (preset?.tapeMm) tapes.set(template.id, { width: preset.tapeMm, dots: tapeDots(preset.height) });
        }
        const { groups } = groupByWidth(limitTo(bound.read(), asked), id => tapes.get(id)?.width);
        if (groups.length) await printGroups(groups, tapes, signal, bound.consume);
      });
    } finally {
      window.removeEventListener("beforeunload", warn);
      release();
      labelQueueRuns.delete(lockName);
      if (activeRun === controller) activeRun = undefined;
    }
  }

  async function printGroups(
    groups: WidthGroup[],
    tapes: Map<string, Tape>,
    signal: AbortSignal,
    consume: (id: string) => void
  ) {
    let width = groups[0]?.tapeMm ?? 0;
    try {
      const outcome = await runQueue({
        groups,
        signal,
        confirmSwap,
        confirmed: consume,
        async print(tapeMm, labels, onProgress, onConnected) {
          width = tapeMm;
          const show = (label: number) =>
            (progress.value = t("pages.label_templates.queue.progress", { label, total: labels.length, width }));
          show(1);
          const images = await renderGroup(labels, tapeMm, tapes, signal);
          if (signal.aborted) return { printed: 0, cancelled: true };
          // Looked up for each job: the printer may have been unplugged or turned off since.
          const device = await ptouch.chooseDevice().catch(error => {
            throw new PtouchError("disconnected", String(error));
          });
          if (signal.aborted) return { printed: 0, cancelled: true };
          return ptouch.printLabels({
            device,
            tapeMm,
            labels: labels.map(entry => async () => {
              onConnected(); // the first is asked for once the printer has answered
              return images.get(entry.id)!;
            }),
            signal,
            onProgress: printed => {
              onProgress(printed);
              show(Math.min(printed + 1, labels.length));
            },
          });
        },
      });
      if (outcome === "done") toast.success(t("pages.label_templates.queue.done"));
      else toast.info(t("pages.label_templates.queue.stopped"));
    } catch (error) {
      if (signal.aborted) return;
      console.warn("Printing the label queue failed", error);
      if (failed.value) {
        toast.error(failed.value.message);
      } else {
        const after =
          error instanceof PtouchError && error.printed > 0 ? t("pages.label_templates.queue.check_last") : "";
        toast.error([ptouchMessage(error, width), after].filter(Boolean).join(" "), {
          description:
            error instanceof PtouchError ? `${error.message} (${error.sent} B sent, ${error.received} B received)` : "",
          duration: 30_000,
        });
      }
    } finally {
      progress.value = "";
    }
  }

  /** Stops before the next label; the one printing cannot be recalled. */
  function cancel() {
    const key = queue.key.value;
    if (key) labelQueueRuns.get(key)?.abort();
    prompt.value?.answer(false);
  }

  function cancelOwnedRun() {
    activeRun?.abort();
    prompt.value?.answer(false);
  }

  watch(
    queue.key,
    () => {
      cancelOwnedRun();
      failed.value = undefined;
    },
    { flush: "sync" }
  );

  onBeforeUnmount(cancelOwnedRun);
</script>

<template>
  <div>
    <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
      <p class="min-w-[min(100%,16rem)] flex-1 text-sm text-muted-foreground">
        {{ $t("pages.label_templates.queue.description") }}
      </p>
      <div class="flex flex-wrap gap-2">
        <Button variant="outline" :disabled="running || !queue.count.value" @click="clear">
          {{ $t("pages.label_templates.queue.clear") }}
        </Button>
        <Button v-if="running" variant="outline" @click="cancel">{{ $t("global.cancel") }}</Button>
        <Button
          :variant="prompt ? 'outline' : 'default'"
          :disabled="running || ptouch.busy.value || !ptouch.supported || !loaded || !grouped.groups.length"
          @click="printQueue"
        >
          <MdiLoading v-if="running" class="mr-2 size-4 animate-spin" />
          <MdiPrinter v-else class="mr-2 size-4" />
          {{ $t("pages.label_templates.queue.print", { count: loaded ? printable : 0 }) }}
        </Button>
      </div>
    </div>

    <p v-if="!ptouch.supported" class="mb-3 text-sm text-muted-foreground">
      {{ $t("components.label_template.print_dialog.ptouch_unsupported") }}
    </p>
    <p v-if="progress" class="mb-3 text-sm font-medium" role="status">{{ progress }}</p>

    <div
      v-if="prompt"
      ref="promptElement"
      role="alertdialog"
      aria-labelledby="swap-message"
      class="mb-4 flex flex-wrap items-center gap-3 rounded-lg border border-primary bg-primary/5 p-4"
    >
      <div id="swap-message" class="min-w-0 flex-1">
        <p v-if="prompt.problem" class="text-sm text-destructive">{{ prompt.problem }}</p>
        <p class="font-medium">{{ $t("pages.label_templates.queue.load", { width: prompt.width }) }}</p>
      </div>
      <Button variant="outline" @click="prompt.answer(false)">{{ $t("pages.label_templates.queue.stop") }}</Button>
      <Button data-continue @click="prompt.answer(true)">{{ $t("pages.label_templates.queue.continue") }}</Button>
    </div>

    <p v-if="!queue.count.value" class="py-12 text-center text-sm text-muted-foreground">
      {{ $t("pages.label_templates.queue.empty") }}
    </p>
    <div v-else-if="loadFailed" class="flex flex-col items-center gap-3 py-12 text-sm">
      <p class="text-muted-foreground">{{ $t("pages.label_templates.queue.load_failed") }}</p>
      <Button variant="outline" @click="retry">{{ $t("pages.label_templates.queue.retry") }}</Button>
    </div>
    <div v-else-if="!loaded" class="py-12 text-center text-muted-foreground">{{ $t("global.loading") }}</div>
    <div v-else class="space-y-4">
      <section
        v-for="section in [
          ...grouped.groups,
          ...(grouped.unprintable.length ? [{ tapeMm: 0, entries: grouped.unprintable, labels: 0 }] : []),
        ]"
        :key="section.tapeMm"
        class="rounded-lg border bg-card"
      >
        <div class="border-b px-4 py-2">
          <h2 class="font-semibold">
            {{
              section.tapeMm
                ? $t("pages.label_templates.queue.group", { width: section.tapeMm })
                : $t("pages.label_templates.queue.unprintable")
            }}
          </h2>
          <p class="text-xs text-muted-foreground">
            {{
              section.tapeMm
                ? $t("pages.label_templates.queue.labels", { count: section.labels })
                : $t("pages.label_templates.queue.unprintable_hint")
            }}
          </p>
        </div>
        <ul class="divide-y">
          <li v-for="entry in section.entries" :key="entry.id" class="flex items-center gap-3 px-4 py-2">
            <div class="min-w-0 flex-1">
              <div class="truncate font-medium">{{ entry.name }}</div>
              <div class="truncate text-xs text-muted-foreground">{{ templateFor(entry.templateId)?.name }}</div>
              <div v-if="failed?.id === entry.id" class="text-xs text-destructive">
                {{ failed.message }}
              </div>
            </div>
            <Input
              :model-value="entry.copies"
              type="number"
              min="1"
              max="100"
              class="h-8 w-16 text-center"
              :disabled="running"
              :aria-label="$t('pages.label_templates.queue.copies', { name: entry.name })"
              @change="setCopies(entry, $event)"
            />
            <Button
              variant="ghost"
              size="icon"
              :disabled="running"
              :aria-label="$t('pages.label_templates.queue.remove', { name: entry.name })"
              @click="queue.remove(entry.id)"
            >
              <MdiClose class="size-4" />
            </Button>
          </li>
        </ul>
      </section>
    </div>
  </div>
</template>
