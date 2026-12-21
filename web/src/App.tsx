// App shell: hash routing between gallery and editor views.

import { useRoute } from "./router";
import { Gallery } from "./views/Gallery";
import { Editor } from "./views/Editor";

export function App() {
  const route = useRoute();

  if (route.view === "editor") {
    return <Editor slug={route.slug} initialCode={route.code} />;
  }
  return <Gallery />;
}