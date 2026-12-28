<script setup lang="ts">
  import DOMPurify from "dompurify";

  const props = defineProps<{ html: string; title: string }>();
  const srcdoc = computed(() => {
    const html = props.html;
    const content = DOMPurify.sanitize(html, {
      ALLOWED_TAGS: [
        "p",
        "div",
        "span",
        "section",
        "article",
        "main",
        "header",
        "footer",
        "h1",
        "h2",
        "h3",
        "h4",
        "h5",
        "h6",
        "a",
        "em",
        "strong",
        "b",
        "i",
        "u",
        "s",
        "blockquote",
        "pre",
        "code",
        "hr",
        "br",
        "ol",
        "ul",
        "li",
        "dl",
        "dt",
        "dd",
        "table",
        "thead",
        "tbody",
        "tr",
        "th",
        "td",
        "caption",
        "sup",
        "sub",
        "ruby",
        "rt",
      ],
      ALLOWED_ATTR: ["colspan", "rowspan"],
      ALLOW_DATA_ATTR: false,
      ALLOW_ARIA_ATTR: false,
    });
    return `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; base-uri 'none'; form-action 'none'">${content}`;
  });
</script>

<template>
  <iframe
    :title="title"
    :srcdoc="srcdoc"
    sandbox=""
    referrerpolicy="no-referrer"
    class="min-h-[40svh] w-full rounded bg-white"
  />
</template>
