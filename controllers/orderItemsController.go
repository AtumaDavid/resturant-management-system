package controller

import (
	"context"
	"net/http"
	"resturant-management-system/database"
	"resturant-management-system/models"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
)

var orderItemCollection *mongo.Collection = database.OpenCollection(database.Client, "orderItem")

type OrderItemPack struct {
	Table_id    *string            `json:"table_id" validate:"required"`
	Order_items []models.OrderItem `json:"order_items" validate:"required,min=1"`
}

func GetOrderItems() gin.HandlerFunc {
	return func(c *gin.Context) {
		var ctx, cancel = context.WithTimeout(context.Background(), 100*time.Second)
		defer cancel()

		result, err := orderItemCollection.Find(ctx, bson.M{})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "error occured while listing order items"})
			return
		}

		var allOrderItems []models.OrderItem
		if err = result.All(ctx, &allOrderItems); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, allOrderItems)
	}
}

func GetOrderItem() gin.HandlerFunc {
	return func(c *gin.Context) {
		var ctx, cancel = context.WithTimeout(context.Background(), 100*time.Second)
		defer cancel()

		orderItemId := c.Param("orderItem_id")
		var orderItem models.OrderItem

		err := orderItemCollection.FindOne(ctx, bson.M{"order_item_id": orderItemId}).Decode(&orderItem)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "order item not found"})
			return
		}

		c.JSON(http.StatusOK, orderItem)
	}
}

func GetOrderItemsByOrder() gin.HandlerFunc {
	return func(c *gin.Context) {
		orderId := c.Param("order_id")

		allOrderItems, err := ItemsByOrder(orderId)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "error occured while listing order items by order"})
			return
		}

		c.JSON(http.StatusOK, allOrderItems)
	}
}

func ItemsByOrder(id string) (OrderItems []primitive.M, err error) {
	var ctx, cancel = context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()

	matchStage := bson.D{{Key: "$match", Value: bson.D{{Key: "order_id", Value: id}}}}

	lookupFoodStage := bson.D{{Key: "$lookup", Value: bson.D{
		{Key: "from", Value: "food"},
		{Key: "localField", Value: "food_id"},
		{Key: "foreignField", Value: "food_id"},
		{Key: "as", Value: "food"},
	}}}
	unwindFoodStage := bson.D{{Key: "$unwind", Value: bson.D{
		{Key: "path", Value: "$food"},
		{Key: "preserveNullAndEmptyArrays", Value: true},
	}}}

	lookupOrderStage := bson.D{{Key: "$lookup", Value: bson.D{
		{Key: "from", Value: "order"},
		{Key: "localField", Value: "order_id"},
		{Key: "foreignField", Value: "order_id"},
		{Key: "as", Value: "order"},
	}}}
	unwindOrderStage := bson.D{{Key: "$unwind", Value: bson.D{
		{Key: "path", Value: "$order"},
		{Key: "preserveNullAndEmptyArrays", Value: true},
	}}}

	lookupTableStage := bson.D{{Key: "$lookup", Value: bson.D{
		{Key: "from", Value: "table"},
		{Key: "localField", Value: "order.table_id"},
		{Key: "foreignField", Value: "table_id"},
		{Key: "as", Value: "table"},
	}}}
	unwindTableStage := bson.D{{Key: "$unwind", Value: bson.D{
		{Key: "path", Value: "$table"},
		{Key: "preserveNullAndEmptyArrays", Value: true},
	}}}

	projectStage := bson.D{{Key: "$project", Value: bson.D{
		{Key: "_id", Value: 0},
		{Key: "order_item_id", Value: 1},
		{Key: "order_id", Value: 1},
		{Key: "quantity", Value: 1},
		{Key: "unit_price", Value: 1},
		{Key: "food_id", Value: 1},
		{Key: "food_name", Value: "$food.name"},
		{Key: "food_image", Value: "$food.food_image"},
		{Key: "table_id", Value: "$table.table_id"},
		{Key: "table_number", Value: "$table.table_number"},
	}}}

	groupStage := bson.D{{Key: "$group", Value: bson.D{
		{Key: "_id", Value: bson.D{
			{Key: "order_id", Value: "$order_id"},
			{Key: "table_id", Value: "$table_id"},
			{Key: "table_number", Value: "$table_number"},
		}},
		{Key: "payment_due", Value: bson.D{{Key: "$sum", Value: "$unit_price"}}},
		{Key: "total_count", Value: bson.D{{Key: "$sum", Value: 1}}},
		{Key: "order_items", Value: bson.D{{Key: "$push", Value: "$$ROOT"}}},
	}}}

	finalProjectStage := bson.D{{Key: "$project", Value: bson.D{
		{Key: "_id", Value: 0},
		{Key: "order_id", Value: "$_id.order_id"},
		{Key: "table_id", Value: "$_id.table_id"},
		{Key: "table_number", Value: "$_id.table_number"},
		{Key: "payment_due", Value: 1},
		{Key: "total_count", Value: 1},
		{Key: "order_items", Value: 1},
	}}}

	result, err := orderItemCollection.Aggregate(ctx, mongo.Pipeline{
		matchStage,
		lookupFoodStage,
		unwindFoodStage,
		lookupOrderStage,
		unwindOrderStage,
		lookupTableStage,
		unwindTableStage,
		projectStage,
		groupStage,
		finalProjectStage,
	})
	if err != nil {
		return nil, err
	}

	if err = result.All(ctx, &OrderItems); err != nil {
		return nil, err
	}

	return OrderItems, nil
}

func CreateOrderItem() gin.HandlerFunc {
	return func(c *gin.Context) {
		var ctx, cancel = context.WithTimeout(context.Background(), 100*time.Second)
		defer cancel()

		var orderItemPack OrderItemPack
		var table models.Table

		if err := c.BindJSON(&orderItemPack); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		validationErr := validate.Struct(orderItemPack)
		if validationErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": validationErr.Error()})
			return
		}

		err := tableCollection.FindOne(ctx, bson.M{"table_id": orderItemPack.Table_id}).Decode(&table)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "table not found"})
			return
		}

		// Check every item before creating the order, so a bad item
		// doesn't leave an empty order behind.
		for i := range orderItemPack.Order_items {
			orderItem := &orderItemPack.Order_items[i]

			if orderItem.Food_id == nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "food_id is required for every order item"})
				return
			}

			var food models.Food
			err := foodCollection.FindOne(ctx, bson.M{"food_id": orderItem.Food_id}).Decode(&food)
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": "food not found: " + *orderItem.Food_id})
				return
			}

			// Use the food's real price, not one sent by the client.
			price := toFixed(*food.Price, 2)
			orderItem.Unit_price = &price

			if validationErr := validate.StructExcept(*orderItem, "Order_id"); validationErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": validationErr.Error()})
				return
			}
		}

		orderId, err := OrderItemOrderCreator(models.Order{Table_id: orderItemPack.Table_id})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "order was not created"})
			return
		}

		now := time.Now().Truncate(time.Second)
		var orderItemsToBeInserted []interface{}

		for _, orderItem := range orderItemPack.Order_items {
			orderItem.Order_id = orderId
			orderItem.Created_at = now
			orderItem.Updated_at = now
			orderItem.ID = primitive.NewObjectID()
			orderItem.Order_item_id = orderItem.ID.Hex()

			orderItemsToBeInserted = append(orderItemsToBeInserted, orderItem)
		}

		insertedOrderItems, err := orderItemCollection.InsertMany(ctx, orderItemsToBeInserted)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "order items were not created"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"order_id":     orderId,
			"inserted_ids": insertedOrderItems.InsertedIDs,
		})
	}
}

func UpdateOrderItem() gin.HandlerFunc {
	return func(c *gin.Context) {
		var orderItem models.OrderItem
		var updateObj primitive.D

		var ctx, cancel = context.WithTimeout(context.Background(), 100*time.Second)
		defer cancel()

		orderItemId := c.Param("orderItem_id")

		if err := c.BindJSON(&orderItem); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		if orderItem.Quantity != nil {
			if err := validate.Var(*orderItem.Quantity, "eq=S|eq=M|eq=L"); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "quantity must be S, M or L"})
				return
			}
			updateObj = append(updateObj, bson.E{Key: "quantity", Value: orderItem.Quantity})
		}

		if orderItem.Food_id != nil {
			var food models.Food
			err := foodCollection.FindOne(ctx, bson.M{"food_id": orderItem.Food_id}).Decode(&food)
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": "food not found"})
				return
			}
			price := toFixed(*food.Price, 2)
			updateObj = append(updateObj, bson.E{Key: "food_id", Value: orderItem.Food_id})
			updateObj = append(updateObj, bson.E{Key: "unit_price", Value: price})
		}

		if len(updateObj) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "no fields to update"})
			return
		}

		orderItem.Updated_at = time.Now().Truncate(time.Second)
		updateObj = append(updateObj, bson.E{Key: "updated_at", Value: orderItem.Updated_at})

		result, err := orderItemCollection.UpdateOne(
			ctx,
			bson.M{"order_item_id": orderItemId},
			bson.D{{Key: "$set", Value: updateObj}},
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "order item update failed"})
			return
		}

		if result.MatchedCount == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "order item not found"})
			return
		}

		c.JSON(http.StatusOK, result)
	}
}
