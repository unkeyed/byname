import { useEntity } from "../routing";
import { cx, PageHeader, scrollArea } from "../ui";
import { McpServer } from "./settings/McpServer";
import { ReauthProvider } from "./settings/Reauth";

export function McpChecker() {
  const { current } = useEntity();
  return (
    <>
      <PageHeader title="MCP checker" context={current?.name} />
      <div className={cx("relative min-h-0 flex-1", scrollArea)}>
        <div className="mx-auto max-w-4xl px-4 py-6 pb-16 md:px-8 md:py-8">
          <p className="mb-6 text-sm text-muted">Check how well agents can connect to your MCP server, understand its tools, and discover what it can do.</p>
          <ReauthProvider>
            <McpServer />
          </ReauthProvider>
        </div>
      </div>
    </>
  );
}
