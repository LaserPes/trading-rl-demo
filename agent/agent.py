import json
import numpy as np
import websocket
import gymnasium as gym
from gymnasium import spaces
from stable_baselines3 import PPO
from stable_baselines3.common.vec_env import DummyVecEnv, VecNormalize
# from stable_baselines3.common.torch_layers import RecurrentActorCriticPolicy
from sb3_contrib import RecurrentPPO
import torch as th
import time
start_time = time.time()
launch_time = time.strftime("%Y%m%d_%H%M%S")
# --- Gym environment через WS ---
class TradingEnv(gym.Env):
    def __init__(self, ws_url="ws://localhost:8080/ws", history_len=10):
        super().__init__()
        self.ws_url = ws_url
        self.ws = None
        self.history_len = history_len  # сколько последних свечей учитывать
        self.history = []

        # Действия: 0 = Hold, 1 = Buy, 2 = Sell
        self.action_space = spaces.Discrete(3)

        # Наблюдения: [balance, position, current_price, sma_fast, sma_slow] * history_len
        self.observation_space = spaces.Box(
            low=0, high=np.inf, shape=(5 * self.history_len,), dtype=np.float32
        )

        self.done = False
    
    def connect(self):
        if self.ws is None:
            self.ws = websocket.create_connection(self.ws_url)
            print("✓ Connected to trading server")
    
    def reset(self, seed=None, options=None):
        super().reset(seed=seed)
        self.connect()  # <-- подключаемся к серверу, если не подключено

        self.ws.send(json.dumps({"type": "reset"}))
        msg = json.loads(self.ws.recv())

        self.done = False
        self.episode_reward = 0
        self.history = [np.array(msg["obs"], dtype=np.float32)] * self.history_len
        return np.concatenate(self.history), {}

    def step(self, action):
        self.ws.send(json.dumps({"type": "step", "action": int(action)}))
        obs, reward, done = self._receive_obs()
        self.history.append(obs)
        if len(self.history) > self.history_len:
            self.history.pop(0)

        terminated = done  # если done приходит с сервера
        truncated = False  # можно в будущем сделать тайм-аут по количеству шагов
        info = {}

        return np.concatenate(self.history), reward, terminated, truncated, info

    def _receive_obs(self):
        msg = json.loads(self.ws.recv())
        obs = np.array(msg["obs"], dtype=np.float32)
        reward = msg.get("reward", 0.0)
        done = msg.get("done", False)
        return obs, reward, done

    def close(self):
        if self.ws:
            self.ws.close()

# --- Env creation ---
env = DummyVecEnv([lambda: TradingEnv()])
env = VecNormalize(env, norm_obs=True, norm_reward=True, clip_obs=10.0)

# --- LSTM ---
policy_kwargs = dict(
    lstm_hidden_size=64,
    n_lstm_layers=1,
)

model = RecurrentPPO(
    "MlpLstmPolicy",
    env,
    verbose=1,
    batch_size=64,
    n_steps=64,
    learning_rate=3e-4,
    policy_kwargs=policy_kwargs,
    device="cuda" if th.cuda.is_available() else "cpu"
)

# --- Learning ---
model.learn(total_timesteps=5000)

# --- Save model ---
filename = f"ppo_ws_trading_{launch_time}"
model.save(filename)
print("Модель сохранена!")

# --- Load model ---
# model = PPO.load("trading_agent_lstm", env=env)

# --- Agent test ---
obs = env.reset()
for _ in range(50):
    action, _ = model.predict(obs)
    obs, reward, done, _ = env.step(action)
    if done:
        obs = env.reset()
    print(f"Action: {action}, Reward: {reward}")
