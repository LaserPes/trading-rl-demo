package main

import (
	"log"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

type Message struct {
	Type   string    `json:"type"`   // "reset" or "step"
	Action int       `json:"action"` // for step
	Obs    []float64 `json:"obs"`    // [balance, position, current_price, sma_fast, sma_slow]
	Reward float64   `json:"reward"`
	Done   bool      `json:"done"`
	Candle *Candle   `json:"candle,omitempty"` // Current candle data
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type Config struct {
	StartMonth string `yaml:"start_month"`
	EndMonth   string `yaml:"end_month"`
	Symbol     string `yaml:"symbol"`
	Interval   string `yaml:"interval"`

	NewsAPIKey string `yaml:"news_api_key"`
}

type Candle struct {
	Timestamp time.Time
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    float64
}

var candles []Candle
var cfg Config

func main() {
	cfg = LoadConfig("config.yaml")
	loadCandleFiles()
	for _, filePath := range filePaths {
		loadedCandles, err := LoadCandlesFromCSV(filePath, ',')

		if err != nil {
			log.Printf("Error loading candles from CSV: %v", err)
			loadedCandles, err = LoadCandlesFromCSV(filePath, ';')
			if err != nil {
				log.Fatal("Failed to load candles from CSV:", err)
			}
		}
		candles = append(candles, loadedCandles...)
		log.Printf("Loaded %d candles from %s", len(loadedCandles), filePath)
	}

	totalCandles := len(candles)
	if totalCandles < windowSlow {
		log.Fatalf("Not enough candles loaded. Need at least %d, got %d", windowSlow, totalCandles)
	}
	log.Printf("Total candles loaded: %d (%.1f days)", totalCandles, float64(totalCandles)/1440)

	http.HandleFunc("/ws", handleWS)
	log.Println("WebSocket server started on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

const (
	windowFast = 10 // Fast SMA window
	windowSlow = 20 // Slow SMA window
)

func calculateSMA(prices []float64, window int) float64 {
	if len(prices) < window {
		return prices[len(prices)-1] // Return last price if not enough data
	}
	sum := 0.0
	for i := len(prices) - window; i < len(prices); i++ {
		sum += prices[i]
	}
	return sum / float64(window)
}

func handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("Upgrade error:", err)
		return
	}
	defer conn.Close()

	if len(candles) < windowSlow {
		log.Println("Not enough candles loaded")
		return
	}

	balance := 1000.0
	position := 0.0
	candleIndex := windowSlow // Start after enough data for SMA
	lastBalance := balance

	for {
		var msg Message
		if err := conn.ReadJSON(&msg); err != nil {
			log.Println("Connection closed")
			break
		}

		switch msg.Type {
		case "reset":
			balance = 1000.0
			position = 0.0
			candleIndex = windowSlow
			lastBalance = balance

			// Calculate initial indicators
			prices := make([]float64, candleIndex)
			for i := 0; i < candleIndex; i++ {
				prices[i] = candles[i].Close
			}
			smaFast := calculateSMA(prices, windowFast)
			smaSlow := calculateSMA(prices, windowSlow)

			currentCandle := candles[candleIndex-1]
			conn.WriteJSON(Message{
				Type:   "obs",
				Obs:    []float64{balance, position, currentCandle.Close, smaFast, smaSlow},
				Candle: &currentCandle,
				Reward: 0,
				Done:   false,
			})

		case "step":
			if candleIndex >= len(candles) {
				// Episode finished
				finalReward := balance - lastBalance
				lastCandle := candles[candleIndex-1]
				prices := make([]float64, candleIndex)
				for i := 0; i < candleIndex; i++ {
					prices[i] = candles[i].Close
				}
				smaFast := calculateSMA(prices, windowFast)
				smaSlow := calculateSMA(prices, windowSlow)

				// Send final observation with all features
				conn.WriteJSON(Message{
					Type:   "obs",
					Obs:    []float64{balance, position, lastCandle.Close, smaFast, smaSlow},
					Candle: &lastCandle,
					Reward: finalReward,
					Done:   true,
				})

				log.Printf("Episode finished - Final Balance: %.2f, Initial: 1000.0, P&L: %.2f%%",
					balance, ((balance-1000.0)/1000.0)*100)
				continue
			}

			currentCandle := candles[candleIndex]
			currentPrice := currentCandle.Close

			// Calculate indicators
			prices := make([]float64, candleIndex+1)
			for i := 0; i <= candleIndex; i++ {
				prices[i] = candles[i].Close
			}
			smaFast := calculateSMA(prices, windowFast)
			smaSlow := calculateSMA(prices, windowSlow)

			// Process action
			var reward float64
			switch msg.Action {
			case 0: // Hold
				reward = 0
			case 1: // Buy
				if position == 0 {
					position = balance / currentPrice
					balance = 0
				}
			case 2: // Sell
				if position > 0 {
					balance = position * currentPrice
					position = 0
					reward = balance - lastBalance
					lastBalance = balance
				}
			}

			// Calculate unrealized profit/loss if holding position
			if position > 0 {
				currentValue := position * currentPrice
				unrealizedPnL := currentValue - (position * candles[candleIndex-1].Close)
				reward += unrealizedPnL
			}

			// Update portfolio value
			portfolioValue := balance
			if position > 0 {
				portfolioValue = position * currentPrice
			}

			conn.WriteJSON(Message{
				Type:   "obs",
				Obs:    []float64{portfolioValue, position, currentPrice, smaFast, smaSlow},
				Candle: &currentCandle,
				Reward: reward,
				Done:   false,
			})

			candleIndex++
		}
	}
}
