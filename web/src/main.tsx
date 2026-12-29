import { StrictMode, useSyncExternalStore } from "react";
import { createRoot } from "react-dom/client";
import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "react-router";
import { rootClient, rootRouter } from "./routing";
import { entityOf } from "./api";
import { lazyPage, Spinner } from "./ui";
import "@fontsource-variable/geist";
import "@fontsource-variable/geist-mono";
import "@fontsource-variable/newsreader/opsz.css";
import "./index.css";

// Sign-in, setup and consent can render without downloading the reporting app.
const EntityPages = lazyPage(
  () => import("./EntityPages").then((m) => m.EntityPages),
  <div className="grid h-full place-items-center"><Spinner /></div>,
);

function App() {
  const slug = useSyncExternalStore(rootRouter.subscribe, () => entityOf(rootRouter.state.location.pathname));
  if (!slug) {
    return (
      <QueryClientProvider client={rootClient}>
        <RouterProvider router={rootRouter} />
      </QueryClientProvider>
    );
  }
  return <EntityPages slug={slug} />;
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
