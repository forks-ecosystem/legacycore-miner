cd /app/legacycore-miner

for f in \
  cmd/legacy-miner/main.go \
  internal/stratum/client.go \
  internal/stratum/protocol.go \
  internal/stratum/subscribe.go \
  internal/stratum/authorize.go \
  internal/stratum/notify.go \
  internal/stratum/submit.go \
  internal/consensus/target.go \
  internal/wire/block.go \
  gpu/gpu.go \
  internal/config/config.go
do
  echo
  echo "========== $f =========="
  cat "$f"
done
