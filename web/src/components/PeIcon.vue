<script setup lang="ts">
import {
  Activity,
  AlertTriangle,
  AlignJustify,
  Archive,
  ArrowDown,
  ArrowDownToLine,
  ArrowUp,
  ArrowUpCircle,
  ArrowUpRight,
  Ban,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Clock,
  Command,
  Copy,
  Crosshair,
  Database,
  Download,
  Eye,
  EyeOff,
  File,
  FileAudio,
  FileImage,
  FileJson,
  FileVideo,
  Film,
  Filter,
  Folder,
  FolderOpen,
  Globe,
  HardDrive,
  History,
  Info,
  KeyRound,
  Layers,
  LayoutGrid,
  Library,
  Link2,
  List,
  ListPlus,
  Lock,
  Magnet,
  Maximize2,
  Menu,
  Minimize2,
  Moon,
  Package,
  PanelRight,
  Pause,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Rows3,
  Rss,
  Save,
  Search,
  Share2,
  ShieldCheck,
  Sliders,
  SlidersHorizontal,
  Stethoscope,
  Sun,
  Terminal,
  Trash2,
  Unlock,
  Upload,
  WrapText,
  Wrench,
  X,
} from "lucide-vue-next";
import { computed, type Component } from "vue";
import type { IconName } from "../views/views";

const props = withDefaults(
  defineProps<{
    name: IconName;
    size?: number;
    strokeWidth?: number;
  }>(),
  {
    size: 14,
    strokeWidth: 1.7,
  },
);

const ICON_MAP: Record<IconName, Component> = {
  capture: Download,
  activity: Activity,
  jobs: Activity,
  watches: Clock,
  library: Library,
  subscriptions: Rss,
  collections: Folder,
  history: History,
  sessions: Layers,
  torrent: Magnet,
  soulseek: Share2,
  encode: Film,
  cookies: KeyRound,
  settings: SlidersHorizontal,
  system: Terminal,

  inspector: PanelRight,
  command: Command,
  search: Search,
  sun: Sun,
  moon: Moon,
  menu: Menu,
  close: X,
  "chevron-down": ChevronDown,
  "chevron-up": ChevronUp,
  "chevron-right": ChevronRight,
  lock: Lock,
  unlock: Unlock,
  eye: Eye,
  "eye-off": EyeOff,
  alert: AlertTriangle,
  info: Info,
  maximize: Maximize2,
  minimize: Minimize2,
  "arrow-down": ArrowDown,
  "arrow-down-to-line": ArrowDownToLine,
  "wrap-text": WrapText,
  filter: Filter,

  copy: Copy,
  check: Check,
  refresh: RefreshCw,
  plus: Plus,
  download: Download,
  archive: Archive,
  upload: Upload,
  save: Save,
  play: Play,
  pause: Pause,
  retry: RotateCcw,
  trash: Trash2,
  ban: Ban,
  shield: ShieldCheck,
  stethoscope: Stethoscope,
  update: ArrowUpCircle,
  wrench: Wrench,
  list: List,
  grid: LayoutGrid,
  "rows-compact": AlignJustify,
  "rows-comfortable": Rows3,
  folder: Folder,
  "folder-open": FolderOpen,
  file: File,
  video: FileVideo,
  audio: FileAudio,
  image: FileImage,
  "arrow-up": ArrowUp,
  external: ArrowUpRight,
  link: Link2,
  batch: ListPlus,
  target: Crosshair,
  terminal: Terminal,
  package: Package,
  "file-json": FileJson,
  "hard-drive": HardDrive,
  database: Database,
  globe: Globe,
  sliders: Sliders,
};

const iconComponent = computed(() => ICON_MAP[props.name]);
</script>

<template>
  <component
    :is="iconComponent"
    :size="size"
    :stroke-width="strokeWidth"
    class="pe-icon"
    aria-hidden="true"
  />
</template>

<style scoped>
.pe-icon {
  flex-shrink: 0;
  display: block;
}
</style>
