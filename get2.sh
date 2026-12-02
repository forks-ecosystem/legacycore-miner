for f in \
  internal/app/app.go \
  internal/app/run.go \
  internal/app/mining.go \
  internal/app/hasher.go \
  internal/app/rpc.go \
  internal/app/tui.go
do
  echo
  echo "========== $f =========="
  cat "$f"
done