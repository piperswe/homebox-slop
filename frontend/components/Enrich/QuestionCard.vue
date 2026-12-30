<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import type { EnrichQuestion } from "~/lib/api/types/data-contracts";
  import { read, problem } from "./shared";
  const props = defineProps<{ question: EnrichQuestion }>();
  const emit = defineEmits<{ answered: [] }>();
  const { t } = useI18n();
  const { tenant, readOnly } = useGarageContext();
  const refreshCount = useRefreshInboxCount();
  const api = useUserApi(null);
  // A vehicle's serial is withheld until the member asks to see identifiers.
  // The answer is refused while it is hidden, so the choices wait for that.
  const revealed = ref<EnrichQuestion>();
  const q = computed(() => revealed.value ?? props.question);
  const hidden = computed(
    () => String(q.value.Subject ?? "").split(":")[0] === "serialNumber" && q.value.Change == null
  );
  type Candidate = {
    id: string;
    merchant: string;
    date: string;
    receiptId: string;
    description: string;
    sku: string;
    quantity: number;
    amount: number | null;
    currency: string;
    eligible: boolean;
    reason: string;
  };
  type Coverage = { warrantyDetails: string; warrantyExpires: string; lifetimeWarranty: boolean };
  type Offer = { current: Coverage; terms: string; termMonths?: number; lifetime: boolean; purchaseDate: string };
  const money = useMoney();
  const receipt = computed(() =>
    q.value.Kind === "receipt_choice" ? (q.value.Proposed as { candidates: Candidate[] }) : undefined
  );
  const purchase = computed(
    () => q.value.Current as { purchaseFrom: string; purchaseDate: string; purchasePrice: number; known: boolean }
  );
  const warranty = computed(() =>
    q.value.Stage === "warranty" && q.value.Subject === "warranty" ? (q.value.Proposed as Offer) : undefined
  );
  const choices = computed(() => (q.value.Choices ?? []) as { ID: string; Label: string }[]);
  const available = computed(() => new Set(choices.value.map(c => c.ID)));
  const actions = computed(() => (receipt.value ? choices.value.filter(c => c.ID === "none") : choices.value));
  const evidence = computed(
    () =>
      (q.value.Evidence ?? []) as {
        url?: string;
        title?: string;
        field?: string;
        kind: string;
        note?: string;
        attachmentId?: string;
      }[]
  );
  watch(tenant, () => {
    revealed.value = undefined;
    note.value = "";
    error.value = "";
  });
  const note = ref(""),
    busy = ref(false),
    error = ref("");
  const valuation = computed(() =>
    q.value.Stage === "value"
      ? (q.value.Proposed as { amount: number; currency: string; justification: string } | null)
      : null
  );
  const needsNote = computed(() => q.value.Kind === "value_note");
  const invalidNote = computed(() => (needsNote.value && !note.value.trim()) || Array.from(note.value).length > 500);
  function shown(value: unknown) {
    if (q.value.Kind === "profile" && value && typeof value === "object") {
      return Object.entries(value)
        .map(([key, v]) =>
          [
            key
              .split(":")
              .pop()
              ?.replace(/([A-Z])/g, " $1")
              .toLowerCase(),
            Array.isArray(v) ? v.join(" + ") : v || "—",
          ].join(" · ")
        )
        .join(" • ");
    }
    return value == null ? t("enrich.withheld") : typeof value === "string" ? value : JSON.stringify(value);
  }
  async function reveal() {
    if (!tenant.value || busy.value) return;
    busy.value = true;
    error.value = "";
    try {
      const open = read(
        await api.enrich.questions(tenant.value, { item: props.question.EntityID, state: "open", identifiers: true })
      );
      const found = open?.find(q => q.ID === props.question.ID);
      if (found && found.Change != null) revealed.value = found;
      else error.value = "enrich.identifiers_refused";
    } catch (e) {
      error.value = problem(e);
    } finally {
      busy.value = false;
    }
  }
  async function answer(choice: string) {
    if (invalidNote.value) return;
    if (!tenant.value || busy.value) return;
    busy.value = true;
    error.value = "";
    try {
      read(
        await api.enrich.answer(
          tenant.value,
          props.question.ID,
          { choice, note: note.value },
          { identifiers: !!revealed.value }
        )
      );
      refreshCount();
      emit("answered");
    } catch (e) {
      error.value = problem(e);
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <section class="space-y-3 rounded-lg border border-primary/30 bg-muted/50 p-4 [overflow-wrap:anywhere]">
    <h3 class="font-semibold">{{ q.Prompt }}</h3>
    <div v-if="hidden" class="space-y-2">
      <p class="text-sm">{{ t("enrich.identifiers_hidden") }}</p>
      <Button variant="outline" :disabled="busy" data-enrich-reveal @click="reveal">{{
        t("garage.show_identifiers")
      }}</Button>
    </div>
    <div v-else-if="valuation" class="space-y-2">
      <p v-if="typeof q.Current === 'number'" class="text-sm">
        {{ t("enrich.current") }} · {{ fmtMoney(q.Current, valuation.currency) }}
      </p>
      <p class="font-medium">{{ t("enrich.proposed") }} · {{ fmtMoney(valuation.amount, valuation.currency) }}</p>
      <p class="whitespace-pre-line text-sm">{{ valuation.justification }}</p>
    </div>
    <template v-else-if="receipt">
      <p
        v-if="purchase.purchaseFrom || purchase.purchaseDate || purchase.known || purchase.purchasePrice"
        class="text-sm"
      >
        {{ t("enrich.current") }} ·
        {{
          [
            purchase.purchaseFrom,
            purchase.purchaseDate && fmtDate(purchase.purchaseDate),
            (purchase.known || purchase.purchasePrice) && money(purchase.purchasePrice),
          ]
            .filter(Boolean)
            .join(" · ")
        }}
      </p>
      <div class="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,13rem),1fr))]">
        <article
          v-for="line in receipt.candidates"
          :key="line.id"
          class="flex min-w-0 flex-col gap-2 rounded-md border bg-background p-3 text-sm"
        >
          <h4 class="font-semibold">{{ line.description }}</h4>
          <span>{{ line.merchant }} · {{ fmtDate(line.date) }}</span>
          <span class="text-muted-foreground">{{
            [line.sku, t("receipts.quantity", { quantity: line.quantity })].filter(Boolean).join(" · ")
          }}</span>
          <strong v-if="line.amount != null" class="text-base tabular-nums"
            >{{ fmtMoney(line.amount, line.currency) }} {{ line.currency }}</strong
          >
          <NuxtLink :to="{ path: '/receipts', query: { id: line.receiptId } }" class="mt-auto underline">{{
            t("receipts.view")
          }}</NuxtLink>
          <Button
            v-if="line.eligible && available.has(line.id)"
            :disabled="busy || readOnly"
            @click="answer(line.id)"
            >{{ t("receipts.use_line") }}</Button
          >
          <p v-else class="font-medium">{{ line.reason || t("enrich.problem.proposal_changed") }}</p>
        </article>
      </div>
    </template>
    <dl v-else-if="warranty" class="grid gap-3 sm:grid-cols-2">
      <div class="space-y-1">
        <dt class="text-sm text-muted-foreground">{{ t("enrich.current") }}</dt>
        <dd v-if="warranty.current.lifetimeWarranty">{{ t("receipts.lifetime") }}</dd>
        <dd v-if="warranty.current.warrantyExpires">{{ fmtDate(warranty.current.warrantyExpires) }}</dd>
        <dd class="whitespace-pre-line">{{ warranty.current.warrantyDetails }}</dd>
      </div>
      <div class="space-y-1">
        <dt class="text-sm text-muted-foreground">{{ t("enrich.proposed") }}</dt>
        <dd class="font-semibold">
          {{
            warranty.lifetime
              ? t("receipts.lifetime")
              : t("receipts.term", { count: warranty.termMonths, date: fmtDate(warranty.purchaseDate) })
          }}
        </dd>
        <dd>{{ warranty.terms }}</dd>
      </div>
    </dl>
    <dl v-else class="grid gap-3 sm:grid-cols-2">
      <div>
        <dt class="text-sm text-muted-foreground">{{ t("enrich.current") }}</dt>
        <dd>{{ shown(q.Current) }}</dd>
      </div>
      <div>
        <dt class="text-sm text-muted-foreground">{{ t("enrich.proposed") }}</dt>
        <dd class="font-medium">{{ shown(q.Proposed) }}</dd>
      </div>
    </dl>
    <div v-if="!receipt && evidence.length" class="text-sm">
      <strong>{{ t("enrich.evidence") }}</strong>
      <ul>
        <li v-for="(source, i) in evidence" :key="i">
          <a
            v-if="source.url && /^https?:\/\//i.test(source.url)"
            :href="source.url"
            class="underline"
            target="_blank"
            rel="noreferrer"
            >{{ source.title || source.url }}</a
          >
          <a
            v-else-if="source.attachmentId"
            :href="api.authURL('/entities/' + q.EntityID + '/attachments/' + source.attachmentId)"
            class="underline"
            target="_blank"
            rel="noreferrer"
            >{{ source.title || t("enrich.attachment") }}</a
          >
          <span v-else>{{
            source.title || (source.field ? t("enrich.field", { field: source.field }) : source.kind)
          }}</span>
          {{ source.note }}
        </li>
      </ul>
    </div>
    <label v-if="!hidden" class="grid gap-1 text-sm">
      <span v-if="needsNote">{{ t("enrich.required_note") }}</span>
      <Input
        v-model="note"
        :required="needsNote"
        :aria-label="t(needsNote ? 'enrich.required_note' : 'enrich.note')"
        :placeholder="needsNote ? '' : t('enrich.note')"
      />
      <span v-if="Array.from(note).length > 500" role="alert">{{ t("enrich.long_note") }}</span>
    </label>
    <div v-if="!hidden" class="flex flex-wrap gap-2">
      <Button
        v-for="(choice, i) in actions"
        :key="choice.ID"
        :variant="i || receipt ? 'outline' : 'default'"
        :disabled="busy || readOnly || invalidNote"
        @click="answer(choice.ID)"
        >{{ receipt ? t("receipts.none") : choice.Label }}</Button
      >
    </div>
    <p v-if="error" role="alert">{{ t(error) }}</p>
  </section>
</template>
