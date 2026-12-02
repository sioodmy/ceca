import React, { useEffect, useRef, useState } from "react";
import type { AudioOutputDevice, AudioOutputState } from "../types";
import { IconBluetoothAudio, IconCheck, IconHeadphones, IconSpeaker } from "./Icons";

interface Props {
  outputs: AudioOutputState;
  isPlaying: boolean;
  onSelect: (id: string) => void;
}

function OutputIcon({ device, size = 18 }: { device: AudioOutputDevice; size?: number }) {
  if (device.is_bluetooth) return <IconBluetoothAudio size={size} />;
  if (device.type === "wired_headphones") return <IconHeadphones size={size} />;
  return <IconSpeaker size={size} />;
}

function deviceSubtitle(device: AudioOutputDevice): string {
  const codec = device.codec ? ` · ${device.codec}` : "";
  switch (device.type) {
    case "bluetooth_headphones":
      return `Bluetooth · Słuchawki${codec}`;
    case "bluetooth_speaker":
      return `Bluetooth · Głośnik${codec}`;
    case "wired_headphones":
      return "Przewodowe";
    case "usb_audio":
      return "USB Audio";
    case "speakers":
      return "To urządzenie";
    default:
      return "Audio";
  }
}

export const AudioOutputPill: React.FC<Props> = ({ outputs, isPlaying, onSelect }) => {
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const active = outputs.active_device;

  useEffect(() => {
    if (!open) return;
    const onDocClick = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener("mousedown", onDocClick);
    return () => document.removeEventListener("mousedown", onDocClick);
  }, [open]);

  const devices = outputs.available_devices.length > 0 ? outputs.available_devices : [active];

  return (
    <div className="output-pill-wrap" ref={wrapRef}>
      <button
        type="button"
        className={`output-pill ${active.is_external ? "is-external" : ""}`}
        onClick={() => setOpen((v) => !v)}
        title="Przełącz wyjście audio"
      >
        <OutputIcon device={active} size={17} />
        <span className="output-pill-name">
          {active.name}
          {active.codec ? ` · ${active.codec}` : ""}
        </span>
        {active.is_bluetooth && (
          <span className={`output-bt-dot ${isPlaying ? "is-pulsing" : ""}`} />
        )}
      </button>

      {open && (
        <div className="output-popover">
          <div className="output-popover-header">
            <div className="output-popover-title">Wyjście audio</div>
            <div className="output-popover-sub">Aktywne urządzenie odtwarzania</div>
          </div>
          <div className="output-popover-list">
            {devices.map((dev) => {
              const isCur = dev.is_active || dev.id === active.id;
              return (
                <button
                  key={dev.id}
                  type="button"
                  className={`output-device-row ${isCur ? "is-active" : ""}`}
                  onClick={() => {
                    onSelect(dev.id);
                    setOpen(false);
                  }}
                >
                  <OutputIcon device={dev} size={20} />
                  <div className="output-device-meta">
                    <div className="output-device-name">{dev.name}</div>
                    <div className="output-device-sub">{deviceSubtitle(dev)}</div>
                  </div>
                  {isCur && <IconCheck size={18} />}
                </button>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
};
