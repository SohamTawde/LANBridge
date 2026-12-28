package main

import (
	"context"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Run once using a provisioning identity. The service itself needs no DDL privileges.
func validator() bson.M {
	schema := bson.M{
		"bsonType": "object", "additionalProperties": false,
		"required": bson.A{"_id", "role", "salt", "hash", "sessions", "revision", "data"},
		"properties": bson.M{
			"google":     bson.M{"bsonType": "string", "minLength": 1, "maxLength": 255},
			"googleonly": bson.M{"bsonType": "bool"},
			"photo":      bson.M{"bsonType": "string", "maxLength": 33000},
			"_id":        bson.M{"bsonType": "string", "pattern": handle.String()},
			"role":       bson.M{"enum": bson.A{"member", "reader", "admin"}},
			"profile":    bson.M{"bsonType": "object", "additionalProperties": false, "properties": bson.M{"name": bson.M{"bsonType": "string", "maxLength": 48}, "avatar": bson.M{"bsonType": "string", "maxLength": 20}}}, "salt": bson.M{"bsonType": "binData"},
			"hash":     bson.M{"bsonType": "binData"},
			"syncdata": bson.M{"bsonType": bson.A{"binData", "null"}}, "syncversion": bson.M{"bsonType": "long", "minimum": 0}, "revision": bson.M{"bsonType": "long", "minimum": 0},
			"data": bson.M{"bsonType": bson.A{"binData", "null"}},
			"sessions": bson.M{"bsonType": "array", "maxItems": 6, "items": bson.M{
				"bsonType": "object", "additionalProperties": false, "required": bson.A{"digest", "expires"},
				"properties": bson.M{
					"remotekey": bson.M{"bsonType": "binData"},
					"inbox": bson.M{"bsonType": "object", "additionalProperties": false,
						"required":   bson.A{"id", "from", "nonce", "ciphertext", "until"},
						"properties": bson.M{"id": bson.M{"bsonType": "string"}, "from": bson.M{"bsonType": "string"}, "nonce": bson.M{"bsonType": "binData"}, "ciphertext": bson.M{"bsonType": "binData"}, "until": bson.M{"bsonType": "date"}}},
					"id": bson.M{"bsonType": "string"}, "label": bson.M{"bsonType": "string"}, "created": bson.M{"bsonType": "date"}, "seen": bson.M{"bsonType": "date"}, "trusted": bson.M{"bsonType": "bool"}, "digest": bson.M{"bsonType": "binData"}, "expires": bson.M{"bsonType": "date"}},
			}},
		},
	}
	return bson.M{"$jsonSchema": schema}
}

// Upgrading an existing deployment is always an explicit provisioning operation.
func migrate(ctx context.Context, db *mongo.Database) error {
	if err := db.RunCommand(ctx, bson.D{{Key: "collMod", Value: "accounts"}, {Key: "validator", Value: validator()}}).Err(); err != nil {
		return err
	}
	return ensureGoogleIndex(ctx, db)
}
func ensureGoogleIndex(ctx context.Context, db *mongo.Database) error {
	_, err := db.Collection("accounts").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "google", Value: 1}}, Options: options.Index().SetName("google_subject").SetUnique(true).SetSparse(true)})
	return err
}
func initialize(ctx context.Context, db *mongo.Database) error {
	if err := db.CreateCollection(ctx, "accounts", options.CreateCollection().SetValidator(validator())); err != nil {
		return err
	}
	_, err := db.Collection("accounts").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "sessions.digest", Value: 1}},
		Options: options.Index().SetName("session_lookup"),
	})
	if err != nil {
		return err
	}
	return ensureGoogleIndex(ctx, db)
}
