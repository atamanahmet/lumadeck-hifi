ifeq ($(OS),Windows_NT)
RUN := "C:/Program Files/Git/bin/sh.exe"
else
RUN := sh
endif

.PHONY: menu setup player screen gateway all

menu setup player screen gateway all:
	$(RUN) scripts/deploy.sh $@
