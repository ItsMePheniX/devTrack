// cn merges Tailwind class names (clsx + tailwind-merge in one package).
// App code imports it from here; components.json points shadcn's "utils"
// alias at this file. The generated files in components/ui import the
// "cn" package directly, as the shadcn CLI writes them.
export { cn } from "cn"
