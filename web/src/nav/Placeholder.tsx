import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../components/ui/card";
import { Badge } from "../components/ui/badge";
import type { NavLeaf } from "./model";

export function Placeholder({ leaf }: { leaf: NavLeaf }) {
  const Icon = leaf.icon;
  return (
    <Card data-testid="placeholder-page">
      <CardHeader>
        <div className="flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-md bg-secondary">
            <Icon className="size-5" />
          </span>
          <div>
            <CardTitle className="flex items-center gap-2">
              {leaf.label}
              <Badge variant="outline">skeleton</Badge>
            </CardTitle>
            <CardDescription data-testid="placeholder-hint">{leaf.hint}</CardDescription>
          </div>
        </div>
      </CardHeader>
      <CardContent>
        <p className="text-sm text-muted-foreground">
          No features here yet — this session is the menu skeleton only. The real page migrates into this
          slot once you pick a variant.
        </p>
      </CardContent>
    </Card>
  );
}
