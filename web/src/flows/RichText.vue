<script setup lang="ts">
import { h, type VNodeChild } from 'vue';
import type { TextNode } from './screen-flows-api.ts';
const props = defineProps<{ nodes?: TextNode[] | null }>();
const tags = new Set(['p', 'br', 'b', 'i', 'u', 'ul', 'ol', 'li']);
function render(node: TextNode): VNodeChild {
  if (node.text !== undefined) return h('bdi', node.text);
  const children = node.children?.map(render) ?? [];
  if (node.tag === 'a' && /^(?:https?:\/\/|mailto:)/i.test(node.href ?? '')) {
    return h('a', { href: node.href, target: '_blank', rel: 'noopener noreferrer' }, children);
  }
  return node.tag && tags.has(node.tag) ? h(node.tag, children) : children;
}
const Content = () => (props.nodes ?? []).map(render);
</script>
<template><div class="screen-rich-text" dir="auto"><Content /></div></template>
