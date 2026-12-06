package db_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestTransactionsNeverAcquireAnotherConnection fails when code inside a
// transaction (pgx.BeginFunc or pool.Begin) queries the pool or calls another
// service that takes ctx without tx. Holding one connection while waiting for
// another deadlocks a small pool (see PR #12).
func TestTransactionsNeverAcquireAnotherConnection(t *testing.T) {
	for _, f := range checkTransactionsInRoot(t, filepath.Join("..", "..")) {
		t.Error(f)
	}
}

func checkTransactionsInRoot(t *testing.T, root string) []string {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var findings []string
	for _, dir := range dirs {
		findings = append(findings, checkTransactionsInDir(t, root, dir)...)
	}
	return findings
}

type pkgFunc struct {
	file       string
	name       string
	recvVar    string
	recvTyp    string
	txParam    string
	poolParams map[string]bool
	body       *ast.BlockStmt
}

func checkTransactionsInDir(t *testing.T, root, dir string) []string {
	t.Helper()
	entries, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var goFiles []string
	for _, f := range entries {
		if !strings.HasSuffix(f, "_test.go") {
			goFiles = append(goFiles, f)
		}
	}
	if len(goFiles) == 0 {
		return nil
	}

	fset := token.NewFileSet()
	files := make([]*ast.File, 0, len(goFiles))
	for _, path := range goFiles {
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files = append(files, f)
	}

	// Map struct types to their pool fields (e.g. Service.db -> db.Pool).
	poolFields := map[string]map[string]bool{}
	funcs := map[string]*pkgFunc{}
	for _, f := range files {
		rel, _ := filepath.Rel(root, fset.File(f.Pos()).Name())
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					for _, field := range st.Fields.List {
						if isPoolType(field.Type) {
							if poolFields[ts.Name.Name] == nil {
								poolFields[ts.Name.Name] = map[string]bool{}
							}
							for _, n := range field.Names {
								poolFields[ts.Name.Name][n.Name] = true
							}
						}
					}
				}
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				pf := &pkgFunc{file: rel, name: d.Name.Name, body: d.Body}
				if d.Recv != nil && len(d.Recv.List) > 0 {
					if len(d.Recv.List[0].Names) > 0 {
						pf.recvVar = d.Recv.List[0].Names[0].Name
					}
					pf.recvTyp = typeName(d.Recv.List[0].Type)
				}
				pf.txParam = txParamName(d.Type.Params)
				pf.poolParams = poolParamNames(d.Type.Params)
				funcs[funcKey(pf.recvTyp, pf.name)] = pf
			}
		}
	}

	var findings []string
	for _, f := range files {
		rel, _ := filepath.Rel(root, fset.File(f.Pos()).Name())
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			var recvVar, recvTyp string
			if fd.Recv != nil && len(fd.Recv.List) > 0 {
				if len(fd.Recv.List[0].Names) > 0 {
					recvVar = fd.Recv.List[0].Names[0].Name
				}
				recvTyp = typeName(fd.Recv.List[0].Type)
			}
			caller := funcKey(recvTyp, fd.Name.Name)
			callerPools := poolParamNames(fd.Type.Params)

			// 1. pgx.BeginFunc(ctx, poolExpr, func(tx pgx.Tx) error { ... })
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !isSelector(call.Fun, "pgx", "BeginFunc") || len(call.Args) < 3 {
					return true
				}
				fn, ok := call.Args[2].(*ast.FuncLit)
				if !ok || fn.Body == nil {
					return true
				}
				poolExpr := exprString(call.Args[1])
				txVar := txParamName(fn.Type.Params)
				pos := fset.Position(call.Pos())
				findings = append(findings, scanTxScope(fset, rel, pos.Line, caller, recvVar, recvTyp, poolExpr, callerPools, txVar, fn.Body, poolFields, funcs)...)
				return true
			})

			// 2. tx, err := poolExpr.Begin(ctx)
			findings = append(findings, scanDirectBegin(fset, rel, caller, recvVar, recvTyp, callerPools, fd.Body, poolFields, funcs)...)
		}
	}
	return findings
}

func scanDirectBegin(fset *token.FileSet, rel, caller, recvVar, recvTyp string, callerPools map[string]bool, body *ast.BlockStmt, poolFields map[string]map[string]bool, funcs map[string]*pkgFunc) []string {
	var findings []string
	var walkBlock func(b *ast.BlockStmt)
	walkBlock = func(b *ast.BlockStmt) {
		for i, stmt := range b.List {
			if as, ok := stmt.(*ast.AssignStmt); ok && len(as.Rhs) == 1 && len(as.Lhs) >= 1 {
				if call, ok := as.Rhs[0].(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Begin" {
						txVar := exprString(as.Lhs[0])
						poolExpr := exprString(sel.X)
						// Skip wrappers that merely forward Begin (e.g. bound.Begin, Lanes.Begin).
						if i+1 < len(b.List) {
							rest := &ast.BlockStmt{List: b.List[i+1:]}
							pos := fset.Position(call.Pos())
							findings = append(findings, scanTxScope(fset, rel, pos.Line, caller, recvVar, recvTyp, poolExpr, callerPools, txVar, rest, poolFields, funcs)...)
						}
					}
				}
			}
			ast.Inspect(stmt, func(n ast.Node) bool {
				if inner, ok := n.(*ast.BlockStmt); ok && inner != b {
					walkBlock(inner)
					return false
				}
				return true
			})
		}
	}
	walkBlock(body)
	return findings
}

func scanTxScope(
	fset *token.FileSet,
	rel string,
	startLine int,
	caller, recvVar, recvTyp, poolExpr string,
	callerPools map[string]bool,
	txVar string,
	root *ast.BlockStmt,
	poolFields map[string]map[string]bool,
	funcs map[string]*pkgFunc,
) []string {
	type frame struct {
		node       ast.Node
		recvVar    string
		recvTyp    string
		txVar      string
		poolExpr   string
		poolParams map[string]bool
		path       []string
	}
	visited := map[string]bool{}
	queue := []frame{{
		node:       root,
		recvVar:    recvVar,
		recvTyp:    recvTyp,
		txVar:      txVar,
		poolExpr:   poolExpr,
		poolParams: callerPools,
		path:       []string{fmt.Sprintf("%s (%s:%d)", caller, rel, startLine)},
	}}
	var findings []string

	isPoolExpr := func(cur frame, e ast.Expr) (string, bool) {
		s := exprString(e)
		if s == "" {
			return "", false
		}
		if cur.poolExpr != "" && s == cur.poolExpr {
			return s, true
		}
		if cur.poolParams[s] {
			return s, true
		}
		if sel, ok := e.(*ast.SelectorExpr); ok && cur.recvVar != "" && exprString(sel.X) == cur.recvVar {
			if poolFields[cur.recvTyp][sel.Sel.Name] {
				return s, true
			}
		}
		return "", false
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		ast.Inspect(cur.node, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			pos := fset.Position(call.Pos())
			callRel := filepath.Base(pos.Filename)

			// Calling a method on a selector: x.Method(...)
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if pName, ok := isPoolExpr(cur, sel.X); ok {
					findings = append(findings, fmt.Sprintf("%s: calls %s.%s inside a transaction (%s:%d); pass tx as a querier or read before opening the transaction",
						strings.Join(cur.path, " -> "), pName, sel.Sel.Name, callRel, pos.Line))
					return true
				}

				// Call on another service dependency on the receiver (e.g. s.config.Ready(ctx))
				// that takes ctx without passing the open tx.
				if xs, ok := sel.X.(*ast.SelectorExpr); ok && cur.recvVar != "" && exprString(xs.X) == cur.recvVar {
					field := xs.Sel.Name
					if hasCtxArg(call.Args) && !hasIdentArg(call.Args, cur.txVar) && field != "log" {
						findings = append(findings, fmt.Sprintf("%s: calls %s.%s.%s(ctx, ...) inside a transaction (%s:%d) without passing tx; read before opening the transaction or pass tx",
							strings.Join(cur.path, " -> "), cur.recvVar, field, sel.Sel.Name, callRel, pos.Line))
						return true
					}
				}

				// Passing a pool as an argument to another call (e.g. db.NameFirstEntity(ctx, s.db, ...)).
				for _, arg := range call.Args {
					if pName, ok := isPoolExpr(cur, arg); ok {
						findings = append(findings, fmt.Sprintf("%s: passes %s to %s inside a transaction (%s:%d); pass tx instead or read before opening the transaction",
							strings.Join(cur.path, " -> "), pName, exprString(call.Fun), callRel, pos.Line))
					}
				}

				// Same-package method call on the same receiver: follow into the helper.
				if cur.recvVar != "" && exprString(sel.X) == cur.recvVar {
					key := funcKey(cur.recvTyp, sel.Sel.Name)
					if pf, ok := funcs[key]; ok && !visited[key] {
						visited[key] = true
						queue = append(queue, frame{
							node:       pf.body,
							recvVar:    pf.recvVar,
							recvTyp:    pf.recvTyp,
							txVar:      pf.txParam,
							poolParams: pf.poolParams,
							path:       append(slices.Clone(cur.path), key),
						})
					}
				}
				return true
			}

			// Same-package package-level function call: check args and follow.
			if id, ok := call.Fun.(*ast.Ident); ok {
				for _, arg := range call.Args {
					if pName, ok := isPoolExpr(cur, arg); ok {
						findings = append(findings, fmt.Sprintf("%s: passes %s to %s inside a transaction (%s:%d); pass tx instead or read before opening the transaction",
							strings.Join(cur.path, " -> "), pName, id.Name, callRel, pos.Line))
					}
				}
				if pf, ok := funcs[id.Name]; ok && !visited[id.Name] {
					visited[id.Name] = true
					queue = append(queue, frame{
						node:       pf.body,
						recvVar:    "",
						recvTyp:    "",
						txVar:      pf.txParam,
						poolParams: pf.poolParams,
						path:       append(slices.Clone(cur.path), id.Name),
					})
				}
			}
			return true
		})
	}
	return findings
}

func isPoolType(e ast.Expr) bool {
	s := strings.TrimPrefix(exprString(e), "*")
	return s == "db.Pool" || s == "Pool" || s == "pgxpool.Pool"
}

func poolParamNames(params *ast.FieldList) map[string]bool {
	if params == nil {
		return nil
	}
	var out map[string]bool
	for _, f := range params.List {
		if isPoolType(f.Type) {
			for _, n := range f.Names {
				if out == nil {
					out = map[string]bool{}
				}
				out[n.Name] = true
			}
		}
	}
	return out
}

func txParamName(params *ast.FieldList) string {
	if params == nil {
		return ""
	}
	for _, f := range params.List {
		s := strings.TrimPrefix(exprString(f.Type), "*")
		if s == "pgx.Tx" || s == "querier" || s == "dbtx" {
			if len(f.Names) > 0 {
				return f.Names[0].Name
			}
		}
	}
	return ""
}

func hasCtxArg(args []ast.Expr) bool {
	for _, a := range args {
		if id, ok := a.(*ast.Ident); ok && id.Name == "ctx" {
			return true
		}
		if call, ok := a.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && exprString(sel.X) == "context" {
				return true
			}
		}
	}
	return false
}

func hasIdentArg(args []ast.Expr, name string) bool {
	if name == "" {
		return false
	}
	for _, a := range args {
		if id, ok := a.(*ast.Ident); ok && id.Name == name {
			return true
		}
	}
	return false
}

func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && exprString(sel.X) == pkg && sel.Sel.Name == name
}

func typeName(e ast.Expr) string {
	if star, ok := e.(*ast.StarExpr); ok {
		e = star.X
	}
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func funcKey(recvTyp, name string) string {
	if recvTyp == "" {
		return name
	}
	return recvTyp + "." + name
}

func exprString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprString(x.X) + "." + x.Sel.Name
	case *ast.StarExpr:
		return "*" + exprString(x.X)
	default:
		return ""
	}
}
