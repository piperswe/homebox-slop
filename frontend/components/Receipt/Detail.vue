<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";
  import { Badge } from "~/components/ui/badge";
  import { Card } from "~/components/ui/card";
  import type { ReceiptOut } from "~/lib/api/types/data-contracts";

  defineProps<{ receipt: ReceiptOut; owner: boolean; busy: boolean; readOnly: boolean }>();
  defineEmits<{ action: [kind: "download" | "delete" | "reparse"] }>();
  const { t } = useI18n();
  const confirming = ref(false);
  const amounts = ["subtotal", "discount", "shipping", "tax", "total"] as const;
</script>

<template>
  <div class="space-y-4 [overflow-wrap:anywhere]">
    <AppPageHeader :title="receipt.filename" :back="{ to: '/receipts', label: t('receipts.title') }">
      <Badge variant="secondary">{{ t("receipts.state." + receipt.state) }}</Badge>
      <template #actions>
        <Button variant="outline" :disabled="busy" @click="$emit('action', 'download')">{{
          t("receipts.download")
        }}</Button>
        <Button
          :disabled="busy || readOnly || !!receipt.claimedLines || receipt.state === 'parsing'"
          @click="$emit('action', 'reparse')"
          >{{ t("receipts.reparse") }}</Button
        >
      </template>
    </AppPageHeader>
    <p v-if="receipt.parseError" role="alert" class="text-destructive">{{ receipt.parseError }}</p>
    <p v-if="receipt.claimedLines" class="text-sm text-muted-foreground">{{ t("receipts.locked") }}</p>
    <template v-if="receipt.state === 'parsed'">
      <Card class="grid gap-5 border p-5 sm:grid-cols-2">
        <dl class="space-y-3">
          <div
            v-for="(value, key) in {
              merchant: receipt.merchant,
              kind: t('receipts.kinds.' + receipt.kind),
              order: receipt.orderNumber,
              date: fmtDate(receipt.orderDate),
            }"
            :key="key"
          >
            <dt class="text-sm text-muted-foreground">{{ t("receipts." + key) }}</dt>
            <dd class="font-medium">{{ value || "—" }}</dd>
          </div>
        </dl>
        <dl class="space-y-3">
          <div
            v-for="key in amounts"
            :key="key"
            class="flex justify-between gap-2 last:border-t last:pt-3 last:font-semibold"
          >
            <dt>{{ t("receipts." + key) }}</dt>
            <dd class="tabular-nums">{{ fmtMoney(receipt[key], receipt.currency) }}</dd>
          </div>
        </dl>
      </Card>
      <h2 class="text-lg font-semibold">{{ t("receipts.lines") }}</h2>
      <Card class="divide-y border">
        <div v-for="line in receipt.lines" :key="line.id" class="flex justify-between gap-3 p-4">
          <div class="min-w-0 space-y-1">
            <p class="font-medium">{{ line.description }}</p>
            <p class="text-sm text-muted-foreground">
              {{ t("receipts.quantity", { quantity: line.quantity }) }} <span v-if="line.sku"> · {{ line.sku }}</span>
            </p>
            <p v-if="line.claims.length" class="text-sm">
              {{ t("receipts.claimed_by") }}
              <NuxtLink
                v-for="claim in line.claims"
                :key="claim.entityId"
                class="ml-1 underline underline-offset-4"
                :to="'/item/' + claim.entityId"
                >{{ claim.entityName }} ({{ claim.quantity }})</NuxtLink
              >
            </p>
          </div>
          <div class="text-right">
            <p class="text-sm text-muted-foreground">{{ t("receipts.net") }}</p>
            {{ fmtMoney(line.net, receipt.currency) }}
          </div>
        </div>
      </Card>
      <div v-if="receipt.notes">
        <h2 class="font-semibold">{{ t("receipts.notes") }}</h2>
        <p class="whitespace-pre-wrap">{{ receipt.notes }}</p>
      </div>
    </template>
    <div v-if="owner" class="flex flex-wrap items-center gap-2 border-t pt-4">
      <template v-if="confirming">
        <p>{{ t("receipts.warning") }}</p>
        <Button variant="outline" @click="confirming = false">{{ t("global.cancel") }}</Button>
        <Button
          variant="destructive"
          :disabled="busy || readOnly || !!receipt.claimedLines"
          @click="
            confirming = false;
            $emit('action', 'delete');
          "
          >{{ t("receipts.confirm") }}</Button
        >
      </template>
      <Button
        v-else
        variant="outline"
        class="text-destructive"
        :disabled="busy || readOnly || !!receipt.claimedLines"
        @click="confirming = true"
        >{{ t("receipts.delete") }}</Button
      >
    </div>
  </div>
</template>
