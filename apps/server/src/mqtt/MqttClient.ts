import mqtt, { MqttClient as MqttClientType } from 'mqtt';

export interface MqttOptions {
  username?: string;
  password?: string;
  protocolVersion?: 3 | 4 | 5;
}

export class MqttClient {
  private client: MqttClientType;

  constructor(
    private readonly brokerUrl: string,
    options: MqttOptions = {},
  ) {
    this.client = mqtt.connect(brokerUrl, {
      username: options.username,
      password: options.password,
      protocolVersion: options.protocolVersion ?? 4,
      protocolId: options.protocolVersion === 3 ? 'MQIsdp' : 'MQTT',
    });

    this.client.on('error', (err) => console.error('MQTT error:', err.message));
    this.client.on('reconnect', () => console.log('MQTT reconnecting...'));
  }

  connect(): Promise<void> {
    return new Promise((resolve, reject) => {
      this.client.once('connect', () => {
        console.log('MQTT connected');
        resolve();
      });

      this.client.once('error', reject);
    });
  }

  publish(topic: string, message: string): void {
    this.client.publish(topic, message);
  }

  subscribe(topic: string): void {
    this.client.subscribe(topic);
  }

  onMessage(handler: (topic: string, message: string) => void): void {
    this.client.on('message', (topic, payload) => {
      handler(topic, payload.toString());
    });
  }
}
