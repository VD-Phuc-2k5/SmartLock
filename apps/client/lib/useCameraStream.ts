'use client';

import { useEffect, useRef, useState } from 'react';
import { API_URL } from './api';

const WEBRTC_URL = (
  process.env.NEXT_PUBLIC_WEBRTC_URL ?? API_URL.replace(/:\d+$/, ':8081')
).replace(/\/$/, '');

/** Luồng camera của khóa qua WebRTC (webrtc-camera.py, cổng 8081). */
export function useCameraStream() {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [state, setState] = useState<
    RTCPeerConnectionState | 'failed' | 'connecting'
  >('connecting');

  useEffect(() => {
    let cancelled = false;
    const pc = new RTCPeerConnection({ iceServers: [] });
    pc.addTransceiver('video', { direction: 'recvonly' });
    pc.ontrack = (event) => {
      const video = videoRef.current;
      if (cancelled || !video) return;
      video.srcObject = event.streams[0] ?? new MediaStream([event.track]);
      void video.play().catch(() => undefined);
    };
    pc.onconnectionstatechange = () => {
      if (!cancelled) setState(pc.connectionState);
    };

    (async () => {
      try {
        await pc.setLocalDescription(await pc.createOffer());
        // Non-trickle ICE: chờ gom candidate (tối đa 5 giây).
        if (pc.iceGatheringState !== 'complete') {
          await new Promise<void>((resolve) => {
            const done = () => {
              window.clearTimeout(timer);
              pc.removeEventListener('icegatheringstatechange', check);
              resolve();
            };
            const check = () => pc.iceGatheringState === 'complete' && done();
            const timer = window.setTimeout(done, 5000);
            pc.addEventListener('icegatheringstatechange', check);
          });
        }
        if (cancelled || !pc.localDescription) return;
        const res = await fetch(WEBRTC_URL + '/offer', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            sdp: pc.localDescription.sdp,
            type: pc.localDescription.type,
          }),
        });
        if (!res.ok) throw new Error('signaling ' + res.status);
        if (!cancelled)
          await pc.setRemoteDescription(
            (await res.json()) as RTCSessionDescriptionInit,
          );
      } catch {
        if (!cancelled) setState('failed');
      }
    })();

    const video = videoRef.current;
    return () => {
      cancelled = true;
      pc.close();
      if (video) video.srcObject = null;
    };
  }, []);

  return { videoRef, state };
}
