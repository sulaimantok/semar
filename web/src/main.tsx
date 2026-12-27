import { QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router";

import { watchOtherTabs } from "@/modules/auth";
import { router } from "@/routes/router";

import "./index.css";
import { createQueryClient } from "./query-client";

const queryClient = createQueryClient();
watchOtherTabs(queryClient);

const root = document.getElementById("root");
if (!root) throw new Error("#root element missing");

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
