self:
{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.services.pxechamp;
  dataDir = "/var/lib/pxechamp";
  consolePort = 2222;
in
{
  options.services.pxechamp = {
    enable = lib.mkEnableOption "PXEChamp, a network boot server that works beside the DHCP server of the router";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "pxechamp.packages.\${system}.default";
      description = "The PXEChamp package.";
    };

    interface = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "end1";
      description = "Interface on which machines are answered. Null takes that of the default route.";
    };

    port = lib.mkOption {
      type = lib.types.port;
      default = 7930;
      description = "Port of the web UI, the boot menu and the images.";
    };

    openFirewall = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = ''
        Open the ports for network boot, the web UI and the console, on `interface` only when one is set.
        Machines get the boot files without a login.
      '';
    };
  };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];

    users.users.pxechamp = {
      isSystemUser = true;
      group = "pxechamp";
      home = dataDir;
    };
    users.groups.pxechamp = { };

    # As packaging/pxechamp.service
    systemd.services.pxechamp = {
      description = "PXEChamp, network boot server";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      startLimitIntervalSec = 600;
      startLimitBurst = 30;
      serviceConfig = {
        Type = "notify";
        ExecStart = lib.escapeShellArgs (
          [
            (lib.getExe cfg.package)
            "serve"
            "--listen"
            ":${toString cfg.port}"
          ]
          ++ lib.optionals (cfg.interface != null) [
            "--interface"
            cfg.interface
          ]
        );
        Restart = "on-failure";
        RestartSec = 5;
        User = "pxechamp";
        Group = "pxechamp";
        StateDirectory = [
          "pxechamp"
          "pxechamp/custom"
        ];
        AmbientCapabilities = "CAP_NET_BIND_SERVICE";
        CapabilityBoundingSet = "CAP_NET_BIND_SERVICE";
        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        PrivateDevices = true;
        ProtectClock = true;
        ProtectControlGroups = true;
        ProtectHostname = true;
        ProtectKernelLogs = true;
        ProtectKernelModules = true;
        ProtectKernelTunables = true;
        RestrictAddressFamilies = [
          "AF_INET"
          "AF_INET6"
          "AF_NETLINK"
          "AF_UNIX"
        ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        RestrictSUIDSGID = true;
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        SystemCallArchitectures = "native";
      };
    };

    networking.firewall =
      let
        ports = {
          allowedTCPPorts = [
            cfg.port
            consolePort
          ];
          allowedUDPPorts = [
            67
            69
            4011
          ];
        };
      in
      lib.mkIf cfg.openFirewall (
        if cfg.interface == null then ports else { interfaces.${cfg.interface} = ports; }
      );
  };
}
