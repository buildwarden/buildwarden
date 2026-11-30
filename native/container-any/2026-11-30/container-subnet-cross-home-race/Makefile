# Scratch recipes for container-subnet-cross-home-race f6-validate-container-any (podman).
W := ../csxhr-validate/dist/warden
O := ../csxhr-out
P := ../csxhr-proj
T := {{.Name}} {{range .Subnets}}{{.Subnet}} {{end}}

# Case 2: two concurrent builds, the runtime's networks sampled while they run.
case2:
	( $(W) build --driver container --runtime podman --tmpdir $(O) -o $(O)/case2a-output $(P) > $(O)/case2a.log 2>&1; echo "case2a exit $$?" >> $(O)/case2a.log ) & \
	( $(W) build --driver container --runtime podman --tmpdir $(O) -o $(O)/case2b-output $(P) > $(O)/case2b.log 2>&1; echo "case2b exit $$?" >> $(O)/case2b.log ) & \
	for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do \
	  sleep 2; echo "--- sample $$i"; podman network ls --format '{{.Name}}' | grep '^warden-' | xargs -r podman network inspect --format '$(T)'; \
	done > $(O)/case2-networks.log 2>&1; \
	wait; tail -n 3 $(O)/case2a.log $(O)/case2b.log

# Case 3: podman network inspect with the design's template (Decision 5), for the tier-0 sample.
case3:
	podman network create --subnet 100.64.250.0/29 warden-csxhr-sample > /dev/null
	podman network inspect --format '$(T)' podman warden-csxhr-sample > $(O)/case3-inspect.txt 2>&1; echo "exit $$?" >> $(O)/case3-inspect.txt
	podman network ls --format '{{.Name}}' > $(O)/case3-ls.txt 2>&1
	cat $(O)/case3-inspect.txt

# Case 4 (a9): how podman network inspect fails on a missing name, the sample network still present.
case4:
	podman network inspect --format '$(T)' podman warden-csxhr-sample warden-gone > $(O)/case4-stdout.txt 2> $(O)/case4-stderr.txt; echo "exit $$?" > $(O)/case4-exit.txt
	@echo "== stdout"; cat $(O)/case4-stdout.txt; echo "== stderr"; cat $(O)/case4-stderr.txt; echo "== exit"; cat $(O)/case4-exit.txt
	podman network rm warden-csxhr-sample

leftover:
	podman network ls
