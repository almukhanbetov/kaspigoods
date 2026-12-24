package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/apiauth"
	"kaspigoods/internal/classifier"
	"kaspigoods/internal/config"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/handler"
	"kaspigoods/internal/integrations/kaspi"
)

const categoriesUsage = `usage:
  importer categories import --source CODE [--create-source --source-name NAME [--demo]] [--format F] [--locale ru]
                             [--sheet S] [--full] [--dry-run] [--strict] [--match] [--adopt] [--adopt-root CODE] FILE...
      formats: json, csv, xml (incl. YML), xlsx, google (taxonomy-with-ids.<locale>.txt), kaspi
  importer categories match  --source CODE [--min-similarity 0.45] [--include-demo]
  importer categories adopt  --source CODE [--root CATEGORY_CODE] [--duplicate-threshold 0.85]
  importer categories mappings [--status proposed] [--source CODE] [--min-confidence 0] [--limit 50]
  importer categories confirm MAPPING_ID [--type exact|broader|narrower|related]
  importer categories reject  MAPPING_ID [--reason TEXT]
  importer categories confirm-placement CATEGORY_ID [--subtree]   confirm one category or a whole branch
  importer categories revoke-placement  CATEGORY_ID [--subtree]
  importer categories set-active CATEGORY_ID true|false [--subtree]
  importer categories review CATEGORY_ID                          review state of a branch
  importer categories tree [--lang ru] [--root REF] [--depth 2] [--class real,unconfirmed]
  importer categories stats
  importer categories job JOB_ID`

const kaspiUsage = `usage (GET requests only; token from KASPI_API_TOKEN, fixtures without it):
  importer kaspi categories [--dry-run] [--match] [--adopt]
  importer kaspi attributes [--codes C1,C2] [--values] [--restart] [--limit N]
  importer kaspi load-attributes [--match] [--adopt] [--full]   staged responses → external attributes (no request)`

const clientsUsage = `usage:
  importer clients create --name NAME --role admin|importer|reviewer|reader [--perm p1,p2] [--expires 720h]
  importer clients list
  importer clients revoke NAME`

const translationsUsage = `usage:
  importer translations export --locale kk [--source CODE] [--all] > file.csv
  importer translations import --locale kk --method manual|machine [--provider NAME] [--from ru] [--entity category|attribute|option|group] FILE.csv
  importer translations machine [--entities category,attribute,option,group] [--from ru] [--to kk] [--root ID] [--dry-run]
      provider: TRANSLATE_PROVIDER=google_v2 + GOOGLE_TRANSLATE_API_KEY (env only); results are machine/unreviewed
  importer translations queue  [--entity category] [--locale kk] [--method machine] [--review unreviewed]
  importer translations review ENTITY ID LOCALE approve|reject|edit [--name TEXT]`

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cliActor() classifier.Actor {
	u := os.Getenv("USER")
	if u == "" {
		u = "cli"
	}
	return classifier.Actor{Type: "user", ID: "cli:" + u}
}

func categoriesCmd(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) == 0 {
		fmt.Println(categoriesUsage)
		return errors.New("subcommand required")
	}
	st := &classifier.Store{Pool: pool}
	fs := flag.NewFlagSet("categories "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "import":
		source := fs.String("source", "", "data source code")
		create := fs.Bool("create-source", false, "create a file_import source if missing")
		sourceName := fs.String("source-name", "", "name of the created source")
		demo := fs.Bool("demo", false, "created source is demo data")
		license := fs.String("license-notes", "", "licence / permission notes of the created source")
		format := fs.String("format", "", "json|csv|xml|xlsx|google|kaspi (default: from file name)")
		locale := fs.String("locale", "ru", "locale of unlabelled name columns")
		sheet := fs.String("sheet", "", "XLSX sheet")
		full := fs.Bool("full", false, "input is a complete snapshot: mark missing nodes as absent")
		dry := fs.Bool("dry-run", false, "validate and preview, roll back")
		strict := fs.Bool("strict", false, "abort on any error")
		match := fs.Bool("match", false, "run automatic matching")
		adopt := fs.Bool("adopt", false, "adopt unmapped nodes as internal categories")
		root := fs.String("adopt-root", "", "internal category code for adopted roots")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *source == "" || fs.NArg() == 0 {
			fmt.Println(categoriesUsage)
			return errors.New("--source and at least one FILE are required")
		}
		if *create {
			if _, err := st.EnsureFileSource(ctx, *source, *sourceName, *demo, *license); err != nil {
				return err
			}
		}
		f := classifier.Format(*format)
		var err error
		if f == "" {
			if f, err = classifier.DetectFormat(fs.Arg(0)); err != nil {
				return err
			}
		}
		var files []classifier.InputFile
		for _, p := range fs.Args() {
			fh, err := os.Open(p)
			if err != nil {
				return err
			}
			defer fh.Close()
			files = append(files, classifier.InputFile{Name: p, R: fh})
		}
		nodes, issues, err := classifier.ParseFiles(f, files, classifier.ParseOptions{DefaultLocale: *locale, Sheet: *sheet})
		if err != nil {
			return err
		}
		res, err := st.ImportNodes(ctx, nodes, issues, classifier.ImportOptions{Source: *source, JobType: handler.JobType(f),
			InputRef: strings.Join(fs.Args(), ","), Actor: cliActor().ID, Full: *full, DryRun: *dry, Strict: *strict,
			Match: *match, Adopt: *adopt, AdoptRoot: *root})
		printIssues(res.Issues, 20)
		_ = printJSON(res)
		return err
	case "match":
		source := fs.String("source", "", "data source code")
		sim := fs.Float64("min-similarity", 0.45, "pg_trgm similarity threshold")
		demo := fs.Bool("include-demo", false, "also propose demo categories")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		n, err := st.Match(ctx, *source, *sim, *demo)
		if err != nil {
			return err
		}
		fmt.Printf("proposals created or updated: %d\n", n)
		return nil
	case "adopt":
		source := fs.String("source", "", "data source code")
		root := fs.String("root", "", "internal category code for adopted roots")
		thr := fs.Float64("duplicate-threshold", 0.85, "skip nodes with a proposal at least this confident")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		res, issues, err := st.Adopt(ctx, *source, classifier.AdoptOptions{Root: *root, DuplicateThreshold: *thr, Actor: cliActor().ID})
		printIssues(issues, 20)
		_ = printJSON(res)
		return err
	case "mappings":
		status := fs.String("status", "proposed", "proposed|confirmed|rejected")
		source := fs.String("source", "", "data source code")
		minc := fs.Float64("min-confidence", 0, "minimum confidence")
		limit := fs.Int("limit", 50, "rows")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		items, total, err := st.Mappings(ctx, classifier.MappingQuery{Status: *status, Source: *source, MinConfidence: *minc, Limit: *limit})
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tSOURCE\tEXTERNAL\tMETHOD\tCONF\tCATEGORY")
		for _, m := range items {
			var names map[string]string
			_ = json.Unmarshal(m.ExternalName, &names)
			fmt.Fprintf(w, "%d\t%s\t%s (%s)\t%s\t%.2f\t%d %s\n", m.ID, m.Source, m.ExternalCode, names["ru"],
				deref(m.Method), derefF(m.Confidence), derefI(m.CategoryID), deref(m.CategoryPath))
		}
		_ = w.Flush()
		fmt.Printf("total: %d\n", total)
		return nil
	case "confirm", "reject":
		typ := fs.String("type", "exact", "mapping type")
		reason := fs.String("reason", "", "reject reason")
		if len(args) < 2 {
			return errors.New("MAPPING_ID required")
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return err
		}
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		var d classifier.MappingDecision
		if args[0] == "confirm" {
			d, err = st.ConfirmMapping(ctx, id, *typ, cliActor())
		} else {
			d, err = st.RejectMapping(ctx, id, *reason, cliActor())
		}
		if err != nil {
			return err
		}
		return printJSON(d)
	case "confirm-placement":
		sub := fs.Bool("subtree", false, "confirm the whole subtree")
		if len(args) < 2 {
			return errors.New("CATEGORY_ID required")
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return err
		}
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		n, err := st.ConfirmPlacement(ctx, id, *sub, cliActor())
		if err != nil {
			return err
		}
		fmt.Printf("confirmed: %d\n", n)
		return nil
	case "revoke-placement", "set-active", "review":
		if len(args) < 2 {
			return errors.New("CATEGORY_ID required")
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return err
		}
		rest := args[2:]
		active := true
		if args[0] == "set-active" {
			if len(rest) == 0 {
				return errors.New("true|false required")
			}
			if active, err = strconv.ParseBool(rest[0]); err != nil {
				return err
			}
			rest = rest[1:]
		}
		sub := fs.Bool("subtree", false, "the whole subtree")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		switch args[0] {
		case "revoke-placement":
			n, err := st.RevokePlacement(ctx, id, *sub, cliActor())
			if err != nil {
				return err
			}
			fmt.Printf("placement revoked: %d\n", n)
		case "set-active":
			n, err := st.SetCategoryActive(ctx, id, *sub, active, cliActor())
			if err != nil {
				return err
			}
			fmt.Printf("changed: %d\n", n)
		default:
			r, err := st.ReviewSummary(ctx, id)
			if err != nil {
				return err
			}
			return printJSON(r)
		}
		return nil
	case "tree":
		lang := fs.String("lang", "ru", "ru|kk|en")
		root := fs.String("root", "", "subtree root (id, code or slug)")
		depth := fs.Int("depth", 2, "levels (0 = all)")
		class := fs.String("class", "", "data classes, comma separated")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var cl []string
		if *class != "" {
			cl = strings.Split(*class, ",")
		}
		t, err := st.Tree(ctx, classifier.TreeQuery{Locale: *lang, Root: *root, MaxDepth: *depth, Classes: cl, ActiveOnly: true})
		if err != nil {
			return err
		}
		var walk func(ns []*classifier.CategoryNode, indent string)
		walk = func(ns []*classifier.CategoryNode, indent string) {
			for _, n := range ns {
				mark := ""
				if n.NameLocale != *lang {
					mark = " [" + n.NameLocale + "]"
				}
				fmt.Printf("%s%s%s  (%s, %d children, id %d)\n", indent, n.Name, mark, n.DataClass, n.ChildrenCount, n.ID)
				walk(n.Children, indent+"  ")
			}
		}
		walk(t.Roots, "")
		fmt.Printf("shown: %d\n", t.Total)
		return nil
	case "stats":
		s, err := st.Stats(ctx)
		if err != nil {
			return err
		}
		return printJSON(s)
	case "job":
		if len(args) < 2 {
			return errors.New("JOB_ID required")
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return err
		}
		j, err := st.Job(ctx, id, 50)
		if err != nil {
			return err
		}
		return printJSON(j)
	}
	fmt.Println(categoriesUsage)
	return fmt.Errorf("unknown categories command %q", args[0])
}

func printIssues(is classifier.Issues, max int) {
	if len(is) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "issues: %d error(s), %d warning(s); by code: %v\n", is.Count(classifier.Error)+is.Count(classifier.Fatal),
		is.Count(classifier.Warning), is.ByCode())
	for i, x := range is {
		if i >= max {
			fmt.Fprintf(os.Stderr, "  … %d more (see importer categories job <id>)\n", len(is)-max)
			break
		}
		fmt.Fprintf(os.Stderr, "  %-7s %-26s line %-5d %s: %s\n", x.Severity, x.Code, x.Line, x.ExternalCode, x.Message)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefF(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}

func derefI(i *int64) int64 {
	if i == nil {
		return 0
	}
	return *i
}

func kaspiCmd(ctx context.Context, pool *pgxpool.Pool, cfg config.Kaspi, args []string) error {
	if len(args) == 0 {
		fmt.Println(kaspiUsage)
		return errors.New("subcommand required")
	}
	src, err := kaspi.Select(cfg.Mode, cfg.BaseURL, cfg.Token, cfg.RPS, cfg.MaxRetries, cfg.FixturesDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "kaspi source: mode=%s data_source=%s\n", src.Mode(), classifier.KaspiSourceCode(src))
	if src.Mode() != "api" {
		fmt.Fprintln(os.Stderr, "KASPI_API_TOKEN is not set: using local fixtures (demo data, NOT Kaspi data)")
	}
	st := &classifier.Store{Pool: pool}
	fs := flag.NewFlagSet("kaspi "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "categories":
		dry := fs.Bool("dry-run", false, "validate and preview, roll back")
		match := fs.Bool("match", true, "run automatic matching")
		adopt := fs.Bool("adopt", false, "adopt unmatched categories under the unplaced node")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		res, err := st.ImportKaspiCategories(ctx, src, classifier.ImportOptions{Actor: cliActor().ID, DryRun: *dry, Match: *match, Adopt: *adopt})
		printIssues(res.Issues, 20)
		_ = printJSON(res)
		return err
	case "load-attributes":
		match := fs.Bool("match", true, "match with existing attributes")
		adopt := fs.Bool("adopt", false, "create attributes (proposed) for unmatched Kaspi attributes")
		full := fs.Bool("full", false, "staged responses are the complete list")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		res, err := st.LoadKaspiAttributes(ctx, classifier.KaspiSourceCode(src), classifier.AttrImportOptions{Actor: cliActor().ID,
			Match: *match, Adopt: *adopt, Full: *full})
		printIssues(res.Issues, 20)
		_ = printJSON(res)
		return err
	case "attributes":
		codes := fs.String("codes", "", "comma-separated external category codes (default: all)")
		values := fs.Bool("values", false, "also fetch enum values")
		restart := fs.Bool("restart", false, "ignore checkpoint")
		limit := fs.Int("limit", 0, "max categories in this run")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var list []string
		if *codes != "" {
			list = strings.Split(*codes, ",")
		}
		res, err := st.StageKaspiAttributes(ctx, src, classifier.StageOptions{Codes: list, WithValues: *values,
			Restart: *restart, Limit: *limit, Actor: cliActor().ID})
		_ = printJSON(res)
		return err
	}
	fmt.Println(kaspiUsage)
	return fmt.Errorf("unknown kaspi command %q", args[0])
}

func clientsCmd(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) == 0 {
		fmt.Println(clientsUsage)
		return errors.New("subcommand required")
	}
	fs := flag.NewFlagSet("clients "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "create":
		name := fs.String("name", "", "client name")
		role := fs.String("role", "reader", "admin|importer|reviewer|reader")
		perms := fs.String("perm", "", "extra permissions, comma separated")
		expires := fs.Duration("expires", 0, "lifetime (e.g. 720h); 0 = no expiry")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *name == "" {
			return errors.New("--name required")
		}
		if !slices.Contains(domain.ClientRoles, domain.Role(*role)) {
			return fmt.Errorf("unknown role %q", *role)
		}
		var extra []domain.Permission
		for _, p := range strings.Split(*perms, ",") {
			if p = strings.TrimSpace(p); p != "" {
				extra = append(extra, domain.Permission(p))
			}
		}
		var exp *time.Time
		if *expires > 0 {
			t := time.Now().Add(*expires)
			exp = &t
		}
		id, token, err := apiauth.CreateClient(ctx, pool, *name, domain.Role(*role), extra, cliActor().ID, exp)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "client %d %q created (role %s). The token is shown ONCE — store it in a secret manager:\n", id, *name, *role)
		fmt.Println(token)
		return nil
	case "list":
		rows, err := pool.Query(ctx, `SELECT id, name, role, coalesce(token_prefix, ''), api_client_effective_permissions(id),
			is_active, expires_at, last_used_at FROM api_clients ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tROLE\tPREFIX\tACTIVE\tEXPIRES\tLAST USED\tPERMISSIONS")
		for rows.Next() {
			var id int64
			var name, role, prefix string
			var perms []string
			var active bool
			var exp, used *time.Time
			if err := rows.Scan(&id, &name, &role, &prefix, &perms, &active, &exp, &used); err != nil {
				return err
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%v\t%s\t%s\t%s\n", id, name, role, prefix, active, ts(exp), ts(used), strings.Join(perms, ","))
		}
		return w.Flush()
	case "revoke":
		if len(args) < 2 {
			return errors.New("NAME required")
		}
		tag, err := pool.Exec(ctx, `UPDATE api_clients SET is_active = false WHERE name = $1`, args[1])
		if err != nil {
			return err
		}
		fmt.Printf("revoked: %d\n", tag.RowsAffected())
		return nil
	}
	fmt.Println(clientsUsage)
	return fmt.Errorf("unknown clients command %q", args[0])
}

func ts(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Format("2006-01-02 15:04")
}

func translationsCmd(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) == 0 {
		fmt.Println(translationsUsage)
		return errors.New("subcommand required")
	}
	st := &classifier.Store{Pool: pool}
	fs := flag.NewFlagSet("translations "+args[0], flag.ContinueOnError)
	locale := fs.String("locale", "kk", "target locale")
	switch args[0] {
	case "export":
		source := fs.String("source", "", "only categories of this data source")
		all := fs.Bool("all", false, "include categories that already have a translation")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		n, err := st.ExportTranslations(ctx, os.Stdout, *locale, *source, !*all)
		fmt.Fprintf(os.Stderr, "exported rows: %d\n", n)
		return err
	case "import":
		method := fs.String("method", "manual", "manual|machine")
		provider := fs.String("provider", "", "translation provider (required for machine)")
		entity := fs.String("entity", "category", "category|attribute|option|group (non-category CSV: ref,name_<locale>)")
		from := fs.String("from", "ru", "source locale of the translation")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("FILE.csv required")
		}
		var r io.Reader
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
		res, err := st.ImportEntityTranslations(ctx, r, *entity, classifier.TranslationImport{Locale: *locale, Method: *method,
			Provider: *provider, From: *from, Actor: cliActor()})
		if err != nil {
			return err
		}
		return printJSON(res)
	}
	fmt.Println(translationsUsage)
	return fmt.Errorf("unknown translations command %q", args[0])
}
